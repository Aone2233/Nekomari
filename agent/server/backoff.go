package server

import (
	"math/rand"
	"time"
)

// 重连退避。
//
// 改动前每一次重连和每一次重试都按固定的 --reconnect-interval（默认 5 秒）来，永远
// 如此：面板挂掉时，每个节点每 5 秒敲一次 WebSocket、每 5 秒发一次注定失败的 POST
// 报告、每 5 秒再拉一次任务 —— 而且每次都写一行日志。十台节点的规模下这只是吵，但
// 形状是错的：真挂久了，日志与连接尝试会按节点数线性堆上去，而这段时间里每一次尝试
// 都注定失败。
//
// 规则：按配置起步（默认 5 秒），每次失败翻倍，封顶 2 分钟，±25% 抖动，成功即重置。
//
// 抖动不是装饰：所有节点同时开始重试、又用同一个间隔，就会一直同相，面板一恢复那
// 一秒会被同一批连接同时打一遍 —— 而刚恢复的时候正是它最脆弱的时候。
const (
	reconnectBaseDelay = 5 * time.Second
	reconnectMaxDelay  = 2 * time.Minute
)

// 每个连接或拉取会话独立统计失败次数，成功后从配置的间隔重新起步。
func reconnectBackoff(failures int) time.Duration {
	base := reconnectBaseDelay
	if seconds := flags.ReconnectInterval; seconds > 0 {
		base = time.Duration(min(seconds, int(reconnectMaxDelay/time.Second))) * time.Second
	}
	// 先限制移位数，避免异常的失败计数溢出。
	shift := min(max(failures, 1)-1, 8)
	delay := min(base<<shift, reconnectMaxDelay)
	quarter := int64(delay) / 4
	delay += time.Duration(rand.Int63n(2*quarter) - quarter)
	return min(max(delay, base), reconnectMaxDelay)
}
