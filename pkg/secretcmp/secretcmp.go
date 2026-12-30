// Package secretcmp 比较密钥而不泄露比较耗时。
//
// 凭据比较必须是恒定时间的：`==` 在第一个不同的字节处就返回，于是调用方可以
// 逐字节地把自动发现 key 或临时分享令牌猜出来。所有与密钥的比较都用它
// （例如 internal/sharelink 的临时分享令牌、web/api/client/autoDiscovery.go 的
// 自动发现 key、web/api/public/oauth_challenge.go 的登录挑战令牌），
// 而不是各自写一个 `==`。
//
// 恒定时间只挡住逐字节的猜测，挡不住整个地试：任何人都能发送的密钥还需要
// internal/attempts 的次数限制。
//
// 长度不同时直接返回 false。长度不是秘密，而 crypto/subtle 本身也要求两个
// 切片等长才能做恒定时间比较。
package secretcmp

import "crypto/subtle"

// Equal 恒定时间比较两个字符串。
func Equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
