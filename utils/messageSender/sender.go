package messageSender

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	logger "github.com/Aone2233/nekomari/utils/log"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Aone2233/nekomari/database"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/utils/messageSender/factory"
)

var (
	currentProvider factory.IMessageSender
	mu              = sync.Mutex{}
	once            = sync.Once{}
)

func CurrentProvider() factory.IMessageSender {
	mu.Lock()
	defer mu.Unlock()
	return currentProvider
}

// Shutdown 销毁当前消息发送 provider，释放其持有的资源。供关闭流程调用。
func Shutdown() error {
	mu.Lock()
	defer mu.Unlock()
	if currentProvider == nil {
		return nil
	}
	err := currentProvider.Destroy()
	currentProvider = nil
	return err
}

func Initialize() {
	once.Do(func() {
		all := factory.GetAllMessageSenders()
		for _, provider := range all {
			if _, err := database.GetMessageSenderConfigByName(provider.GetName()); err == nil {
				continue
			}
			// 如果数据库中没有该提供者的配置，则保存默认配置
			config := provider.GetConfiguration()
			configBytes, err := json.Marshal(config)
			if err != nil {
				logger.Errorf("message-sender", "Failed to marshal config for provider %s: %v", provider.GetName(), err)
				return
			}
			if err := database.SaveMessageSenderConfig(&models.MessageSenderProvider{
				Name:     provider.GetName(),
				Addition: string(configBytes),
			}); err != nil {
				logger.Errorf("message-sender", "Failed to save default config for provider %s: %v", provider.GetName(), err)
				return
			}
		}
	})
	NotificationMethod, _ := config.GetAs[string](config.NotificationMethodKey, "none")
	if strings.HasPrefix(NotificationMethod, "plugin:") {
		return
	}

	if NotificationMethod == "" || NotificationMethod == "none" {
		LoadProvider("empty", "{}")
		return
	}

	// 尝试从数据库加载配置
	senderConfig, err := database.GetMessageSenderConfigByName(NotificationMethod)
	if err != nil {
		// 如果没有找到配置，使用empty provider
		LoadProvider("empty", "{}")
		return
	}
	LoadProvider(NotificationMethod, senderConfig.Addition)
}

// requestAddress matches an address in the error of a failed request: quoted after the
// method, as net/http and net/url write it, or bare. A part that net/url read as the port
// can be the end of a token that was joined to an endpoint without a slash.
var requestAddress = regexp.MustCompile(`(?i)\b((?:get|post|put|patch|delete|head|parse|invalid port) )"(?:[^"\\]|\\.)*"|https?://[^\s"']+`)

// withoutAddresses drops the addresses from a provider's error. A bot token or a webhook
// key is part of them, and the error goes to the audit log, which every staff tier can read.
func withoutAddresses(err error) error {
	if err == nil {
		return nil
	}
	if text := requestAddress.ReplaceAllString(err.Error(), "${1}[address]"); text != err.Error() {
		return errors.New(text)
	}
	return err
}

// notificationsEnabled falls back to the default of the panel, see config.Settings: GetAs saves the
// fallback when there is no setting. One that cannot be read is an error and stays as it is.
func notificationsEnabled() (bool, error) {
	return config.GetAs[bool](config.NotificationEnabledKey, true)
}

func SendTextMessage(message string, title string) error {
	enabled, err := notificationsEnabled()
	if err != nil || !enabled {
		return err
	}
	method, err := config.GetAs[string](config.NotificationMethodKey, "none")
	if err != nil {
		return err
	}
	if handled, err := sendToPlugin(method, Notification{Title: title, Message: message}, "Message sent: ", "Failed to send message"); handled {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if currentProvider == nil {
		return fmt.Errorf("message sender provider is not initialized")
	}
	for i := 0; i < 3; i++ {
		err = withoutAddresses(currentProvider.SendTextMessage(message, title))
		if err == nil {
			auditlog.Log("", "", "Message sent: "+title, "info")
			return nil
		}
	}
	auditlog.Log("", "", "Failed to send message after 3 attempts: "+err.Error()+","+title, "error")
	return err
}

// sendToPlugin delivers through a plugin's channel, with the attempts and the audit rows
// that the built-in providers have. It reports false if method names a built-in provider.
func sendToPlugin(method string, notification Notification, sent, failed string) (bool, error) {
	for attempt := 1; ; attempt++ {
		found, err := CallNotificationChannel(context.Background(), method, notification)
		if !found {
			if !strings.HasPrefix(method, "plugin:") {
				return false, nil
			}
			err = errors.New("configured plugin notification channel is unavailable")
		}
		if err == nil {
			auditlog.Log("", "", sent+notification.Title, "info")
			return true, nil
		}
		// After a timeout the message may be on its way: do not send it twice.
		if !found || attempt == 3 || errors.Is(err, ErrChannelTimeout) {
			auditlog.Log("", "", fmt.Sprintf("%s through %s (attempt %d): %v,%s", failed, method, attempt, err, notification.Title), "error")
			return true, err
		}
	}
}

// SendNotification 是通知发送的统一实现：解析事件中的客户端 UUID（外部传入可只含
// UUID 字段）后委托 SendEvent。内部调用与 admin:sendNotification RPC 共用此实现。
func SendNotification(event models.EventMessage) error {
	if len(event.Clients) > 0 {
		eventClients := make([]models.Client, 0, len(event.Clients))
		for _, c := range event.Clients {
			if c.UUID == "" {
				continue
			}
			if full, err := clients.GetClientByUUID(c.UUID); err == nil {
				full.Token = "" // the agent's credential is no part of a message
				eventClients = append(eventClients, full)
			}
		}
		if len(eventClients) == 0 {
			return fmt.Errorf("none of the specified clients exist")
		}
		event.Clients = eventClients
	}
	return SendEvent(event)
}

func SendEvent(event models.EventMessage) error {
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	} else {
		event.Time = event.Time.UTC()
	}
	enabled, err := notificationsEnabled()
	if err != nil || !enabled {
		return err
	}
	cfg, err := config.GetMany(map[string]any{
		config.NotificationTemplateKey: "{{emoji}}{{emoji}}{{emoji}}\nEvent: {{event}}\nClients: {{client}}\nMessage: {{message}}\nTime: {{time}}",
	})
	if err != nil {
		return err
	}
	method, err := config.GetAs[string](config.NotificationMethodKey, "none")
	if err != nil {
		return err
	}
	messageTemplate := parseTemplate(cfg[config.NotificationTemplateKey].(string), event)
	if handled, err := sendToPlugin(method, Notification{Event: event, Title: fmt.Sprint(event.Event), Message: messageTemplate}, "Event message sent: ", "Failed to send event message"); handled {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if currentProvider == nil {
		return fmt.Errorf("message sender provider is not initialized")
	}

	// 检查提供者是否实现了 IEventMessageSender 接口
	if eventSender, ok := currentProvider.(factory.IEventMessageSender); ok {
		// 如果实现了,直接调用 SendEvent
		for i := 0; i < 3; i++ {
			err = withoutAddresses(eventSender.SendEvent(event))
			if err == nil || err.Error() == "short response: \x00\x00\x00\x1a\x00\x00\x00" {
				auditlog.Log("", "", "Event message sent: "+fmt.Sprint(event.Event), "info")
				return nil
			}
		}
		auditlog.Log("", "", "Failed to send event message after 3 attempts: "+err.Error()+","+fmt.Sprint(event.Event), "error")
		return err
	}

	// 如果没有实现,使用模板格式化为文本消息
	for i := 0; i < 3; i++ {
		err = withoutAddresses(currentProvider.SendTextMessage(messageTemplate, fmt.Sprint(event.Event)))
		if err == nil || err.Error() == "short response: \x00\x00\x00\x1a\x00\x00\x00" { // QQ 会返回这个错误，但实际上消息是发送成功的
			auditlog.Log("", "", "Event message sent: "+fmt.Sprint(event.Event), "info")
			return nil
		}
	}
	auditlog.Log("", "", "Failed to send event message after 3 attempts: "+err.Error()+","+fmt.Sprint(event.Event), "error")
	return err
}

// parseTemplate 通过反射解析 event 持有的结构体的所有字段，将模板中的 {{fieldName}}
// 占位符替换为对应值（字段名小写，如 {{event}}、{{time}}、{{message}}、{{emoji}}）。
// 为兼容旧模板，Clients 字段同时支持 {{client}}（旧）与 {{clients}}（新）两种占位符。
// event 为非结构体（如 map 等）时原样返回模板。
func parseTemplate(messageTemplate string, event any) string {
	eventValue := reflect.ValueOf(event)
	if eventValue.Kind() == reflect.Pointer {
		eventValue = eventValue.Elem()
	}
	if eventValue.Kind() != reflect.Struct {
		return messageTemplate
	}
	eventType := eventValue.Type()
	result := messageTemplate
	for i := 0; i < eventType.NumField(); i++ {
		field := eventType.Field(i)
		placeholder := "{{" + strings.ToLower(field.Name) + "}}"
		value := formatTemplateField(field.Name, eventValue.Field(i))
		result = strings.ReplaceAll(result, placeholder, value)
		if field.Name == "Clients" {
			result = strings.ReplaceAll(result, "{{client}}", value)
		}
	}
	return result
}

// formatTemplateField 将事件字段格式化为模板占位符的值：
// 字符串字段直接取值；any 字段取其实际值格式化；Clients 字段拼接客户端名称
// （无名称时回退为 UUID）；Time 字段按服务器本地时区格式化为 RFC3339；其余类型返回空串。
func formatTemplateField(fieldName string, v reflect.Value) string {
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return ""
		}
		return fmt.Sprint(v.Interface())
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Slice:
		if fieldName == "Clients" {
			clientNames := make([]string, 0, v.Len())
			for i := 0; i < v.Len(); i++ {
				clientValue := v.Index(i)
				name := clientValue.FieldByName("Name").String()
				if strings.TrimSpace(name) == "" {
					name = clientValue.FieldByName("UUID").String()
				}
				clientNames = append(clientNames, name)
			}
			return strings.Join(clientNames, ", ")
		}
	case reflect.Struct:
		if t, ok := v.Interface().(time.Time); ok {
			return t.In(time.Local).Format("2006-01-02 15:04:05")
		}
	}
	return ""
}
