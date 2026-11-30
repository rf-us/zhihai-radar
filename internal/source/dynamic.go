package source

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// Dynamic 在"离线快照"与"实时知乎"之间按当前设置分流。
//
// 两个设计取舍：
//   - 分流在每次调用时判断，所以界面上切模式不需要重启进程；
//   - 实时失败且属于"环境类"错误（断网、限流、配额）时回落到快照，
//     并把原因记进上下文里，由编排层写成降级说明——不能静默回落，
//     否则用户会把昨天的快照数字当成今天的行情。
type Dynamic struct {
	// Fixture 是回落目标，通常是离线快照；也为空实现。
	Fixture Source
	// Live 返回实时数据源；没有凭证时返回 Unavailable。
	Live func() Source
	// Mode 返回当前模式（fixture | zhihu）。
	Mode func() string
}

type fallbackKey struct{}

// FallbackLog 收集本次分析里发生过的回落。
type FallbackLog struct {
	mu      sync.Mutex
	reasons []string
}

func (l *FallbackLog) add(reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, existing := range l.reasons {
		if existing == reason {
			return
		}
	}
	l.reasons = append(l.reasons, reason)
}

// Reasons 返回去重后的回落原因。
func (l *FallbackLog) Reasons() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.reasons...)
}

// WithFallbackLog 把回收器放进上下文；没有回收器时回落照样发生，只是不记录。
func WithFallbackLog(ctx context.Context) (context.Context, *FallbackLog) {
	log := &FallbackLog{}
	return context.WithValue(ctx, fallbackKey{}, log), log
}

func logFallback(ctx context.Context, reason string) {
	if log, ok := ctx.Value(fallbackKey{}).(*FallbackLog); ok && log != nil {
		log.add(reason)
	}
}

// fallbackable 判断实时错误是否值得回落。
// 凭证错误不回落：那是配置问题，用旧快照把错误盖住只会让人更晚发现。
func fallbackable(err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrUnauthorized):
		return false
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrRateLimited),
		errors.Is(err, ErrQuotaExhausted), errors.Is(err, context.DeadlineExceeded):
		return true
	}
	return false
}

func (d *Dynamic) live() Source { return d.Live() }

func (d *Dynamic) usingLive() bool { return d.Mode() == "zhihu" }

func (d *Dynamic) posts(ctx context.Context, label string, fn func(Source) ([]Post, error)) ([]Post, error) {
	if !d.usingLive() {
		return fn(d.Fixture)
	}
	out, err := fn(d.live())
	if err == nil {
		return out, nil
	}
	if !fallbackable(err) {
		return nil, err
	}
	snapshot, snapErr := fn(d.Fixture)
	if snapErr != nil {
		// 快照也没有这一档：把实时错误抛出去，它更有诊断价值。
		return nil, err
	}
	logFallback(ctx, label+"："+shortErr(err))
	return snapshot, nil
}

func (d *Dynamic) SearchZhihu(ctx context.Context, keyword string, count int) ([]Post, error) {
	return d.posts(ctx, "知乎搜索", func(s Source) ([]Post, error) { return s.SearchZhihu(ctx, keyword, count) })
}

func (d *Dynamic) SearchGlobal(ctx context.Context, keyword string, count int) ([]Post, error) {
	return d.posts(ctx, "全网搜索", func(s Source) ([]Post, error) { return s.SearchGlobal(ctx, keyword, count) })
}

func (d *Dynamic) Hot(ctx context.Context, limit int) ([]Post, error) {
	return d.posts(ctx, "热榜", func(s Source) ([]Post, error) { return s.Hot(ctx, limit) })
}

func (d *Dynamic) Ask(ctx context.Context, prompt string) (string, error) {
	if !d.usingLive() {
		return d.Fixture.Ask(ctx, prompt)
	}
	out, err := d.live().Ask(ctx, prompt)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	if err != nil && !fallbackable(err) {
		return "", err
	}
	snapshot, snapErr := d.Fixture.Ask(ctx, prompt)
	if snapErr != nil {
		return "", err
	}
	logFallback(ctx, "直答："+shortErr(err))
	return snapshot, nil
}

// shortErr 把回落原因压成一句话，够写在降级说明里。
func shortErr(err error) string {
	if err == nil {
		return "实时结果为空"
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "source: ")
	if idx := strings.LastIndex(msg, ": "); idx > 0 && len(msg) > 60 {
		msg = msg[idx+2:]
	}
	runes := []rune(msg)
	if len(runes) > 60 {
		msg = string(runes[:60]) + "…"
	}
	return msg
}
