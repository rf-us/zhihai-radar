// Package erpticket 签发/校验公网 ERP UI 的一次性访问票据。
//
// 为什么需要它：ERP UI 代理只绑 127.0.0.1，公网用户必须经过一层暴露。
// 直接把代理挂到公网等于把「持有主机设备指纹的演示管理员界面」公开。
// 这里用 HMAC 签一个短时票据：只有从雷达 authenticated 会话点「打开 ERP」
// 拿到的票据才能换取访问 Cookie，之后 UI 的 /api 请求靠 Cookie 放行。
package erpticket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	ErrMalformed = errors.New("erpticket: 票据格式不正确")
	ErrSignature = errors.New("erpticket: 票据签名不匹配")
	ErrExpired   = errors.New("erpticket: 票据已过期")
)

type claims struct {
	SID string `json:"sid"`
	Exp int64  `json:"exp"`
}

// Sign 为一次 ERP UI 访问签发短时票据。sid 只用于审计/绑定，可为空。
func Sign(secret []byte, sid string, now time.Time, ttl time.Duration) string {
	payload, _ := json.Marshal(claims{SID: sid, Exp: now.Add(ttl).Unix()})
	body := base64.RawURLEncoding.EncodeToString(payload)
	return body + "." + sign(secret, body)
}

// Verify 校验票据并返回签发时的 sid。
func Verify(secret []byte, token string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", ErrMalformed
	}
	if !hmac.Equal([]byte(parts[1]), []byte(sign(secret, parts[0]))) {
		return "", ErrSignature
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", ErrMalformed
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", ErrMalformed
	}
	if now.Unix() >= c.Exp {
		return "", ErrExpired
	}
	return c.SID, nil
}

func sign(secret []byte, body string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
