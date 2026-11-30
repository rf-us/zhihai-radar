package source

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// stubSource 只回固定结果，用来观察 Dynamic 把调用分给了谁。
type stubSource struct {
	posts []Post
	err   error
	asked int
}

func (s *stubSource) SearchZhihu(context.Context, string, int) ([]Post, error) { return s.posts, s.err }
func (s *stubSource) SearchGlobal(context.Context, string, int) ([]Post, error) {
	return s.posts, s.err
}
func (s *stubSource) Hot(context.Context, int) ([]Post, error) { return s.posts, s.err }
func (s *stubSource) Ask(context.Context, string) (string, error) {
	s.asked++
	if s.err != nil {
		return "", s.err
	}
	return "answer", nil
}

func newDynamic(mode string, live, fallback Source) *Dynamic {
	return &Dynamic{
		Fixture: fallback,
		Live:    func() Source { return live },
		Mode:    func() string { return mode },
	}
}

func TestDynamicUsesFixtureInFixtureMode(t *testing.T) {
	live := &stubSource{err: errors.New("不该被调用")}
	fixture := &stubSource{posts: []Post{{Title: "快照"}}}
	d := newDynamic("fixture", live, fixture)

	posts, err := d.SearchZhihu(context.Background(), "咖啡机", 5)
	if err != nil || len(posts) != 1 || posts[0].Title != "快照" {
		t.Fatalf("应直接用快照，得到 %v %v", posts, err)
	}
}

func TestDynamicFallsBackOnRateLimit(t *testing.T) {
	live := &stubSource{err: ErrRateLimited}
	fixture := &stubSource{posts: []Post{{Title: "快照"}}}
	d := newDynamic("zhihu", live, fixture)

	ctx, log := WithFallbackLog(context.Background())
	posts, err := d.SearchZhihu(ctx, "咖啡机", 5)
	if err != nil {
		t.Fatalf("限流时应回落而不是报错：%v", err)
	}
	if len(posts) != 1 || posts[0].Title != "快照" {
		t.Fatalf("应回落到快照，得到 %v", posts)
	}
	reasons := log.Reasons()
	if len(reasons) != 1 || !strings.Contains(reasons[0], "知乎搜索") {
		t.Fatalf("应记录回落原因，得到 %v", reasons)
	}
}

func TestDynamicDoesNotFallbackOnBadCredential(t *testing.T) {
	live := &stubSource{err: ErrUnauthorized}
	fixture := &stubSource{posts: []Post{{Title: "快照"}}}
	d := newDynamic("zhihu", live, fixture)

	ctx, log := WithFallbackLog(context.Background())
	if _, err := d.SearchZhihu(ctx, "咖啡机", 5); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("凭证错误应直接抛出，得到 %v", err)
	}
	if len(log.Reasons()) != 0 {
		t.Fatal("凭证错误不应记录为回落")
	}
}

func TestDynamicReturnsLiveErrorWhenFixtureAlsoEmpty(t *testing.T) {
	live := &stubSource{err: ErrQuotaExhausted}
	fixture := &stubSource{err: errors.New("没有这个品类的快照")}
	d := newDynamic("zhihu", live, fixture)

	ctx, log := WithFallbackLog(context.Background())
	_, err := d.SearchZhihu(ctx, "筋膜枪", 5)
	if !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("快照也没有时应抛实时错误，得到 %v", err)
	}
	if len(log.Reasons()) != 0 {
		t.Fatal("未真正回落时不应记录")
	}
}

func TestDynamicAskFallsBack(t *testing.T) {
	live := &stubSource{err: ErrRateLimited}
	fixture := &stubSource{}
	d := newDynamic("zhihu", live, fixture)
	answer, err := d.Ask(context.Background(), "prompt")
	if err != nil || answer != "answer" || fixture.asked != 1 {
		t.Fatalf("直答应回落到快照：answer=%q err=%v asked=%d", answer, err, fixture.asked)
	}
}
