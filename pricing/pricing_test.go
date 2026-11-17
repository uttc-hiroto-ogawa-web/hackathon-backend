package pricing

import (
	"context"
	"errors"
	"net"
	"net/url"
	"testing"
)

func TestBuildDistribution(t *testing.T) {
	if BuildDistribution(nil, 10) != nil {
		t.Fatal("empty should be nil")
	}
	d := BuildDistribution([]int{100, 200, 300, 400, 500}, 4)
	if d.Stats.Min != 100 || d.Stats.Max != 500 || d.Stats.Median != 300 || d.Stats.Mean != 300 {
		t.Fatalf("stats: %+v", d.Stats)
	}
	total := 0
	for _, b := range d.Bins {
		total += b.Count
	}
	if total != 5 {
		t.Fatalf("bins must cover all: %d", total)
	}
	same := BuildDistribution([]int{500, 500}, 10)
	if len(same.Bins) != 1 || same.Bins[0].Count != 2 {
		t.Fatalf("same price: %+v", same.Bins)
	}
}

func TestValidateImageURL(t *testing.T) {
	ok := []string{"https://thumbnail.image.rakuten.co.jp/a.jpg", "https://item-shopping.c.yimg.jp/i/x.jpg", "https://shop.r10s.jp/x.png"}
	bad := []string{
		"http://thumbnail.image.rakuten.co.jp/a.jpg", "https://evil.example.com/a.jpg",
		"https://rakuten.co.jp.evil.com/a.jpg", "https://127.0.0.1/a.jpg",
		"https://169.254.169.254/latest", "https://user@a.rakuten.co.jp/x", "file:///etc/passwd",
	}
	for _, s := range ok {
		u, _ := url.Parse(s)
		if err := validateImageURL(u); err != nil {
			t.Errorf("%s should be allowed: %v", s, err)
		}
	}
	for _, s := range bad {
		u, _ := url.Parse(s)
		if err := validateImageURL(u); err == nil {
			t.Errorf("%s should be rejected", s)
		}
	}
}

func TestIsForbiddenIP(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "0.0.0.0", "::1"} {
		if !isForbiddenIP(parseIP(s)) {
			t.Errorf("%s should be forbidden", s)
		}
	}
	if isForbiddenIP(parseIP("8.8.8.8")) {
		t.Error("8.8.8.8 should be allowed")
	}
}

func TestParseMatchResults(t *testing.T) {
	m, err := parseMatchResults("```json\n{\"results\":[{\"n\":1,\"same\":true},{\"n\":2,\"same\":false},{\"n\":9,\"same\":true}]}\n```", 3)
	if err != nil || !m[1] || m[2] || m[9] {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := parseMatchResults("not json", 3); err == nil {
		t.Fatal("want error")
	}
}

type fakeSource struct {
	id         string
	configured bool
	cands      []Candidate
	err        error
}

func (f *fakeSource) ID() string       { return f.id }
func (f *fakeSource) Label() string    { return f.id }
func (f *fakeSource) Configured() bool { return f.configured }
func (f *fakeSource) Search(ctx context.Context, q string, n int) ([]Candidate, error) {
	return f.cands, f.err
}

type fakeGen struct{ err error }

func (g *fakeGen) GenerateJSON(ctx context.Context, s, p string, imgs []Image) (string, error) {
	return `{"results":[]}`, g.err
}

func TestServiceNoSources(t *testing.T) {
	s := &Service{Sources: []Source{&fakeSource{id: "a"}}, Matcher: &Matcher{Gen: &fakeGen{}, Fetcher: NewImageFetcher()}}
	if _, err := s.Analyze(context.Background(), "x", Image{}); !errors.Is(err, ErrNoSources) {
		t.Fatalf("got %v", err)
	}
}

func TestServiceMatchUnavailable(t *testing.T) {
	// 画像が取得できる候補が無ければAI呼び出しは発生せず「一致なし」になる(エラーではない)
	src := &fakeSource{id: "a", configured: true, cands: []Candidate{{Title: "t", Price: 100, ImageURL: "https://evil.example.com/x.jpg"}}}
	s := &Service{Sources: []Source{src}, Matcher: &Matcher{Gen: &fakeGen{}, Fetcher: NewImageFetcher()}}
	res, err := s.Analyze(context.Background(), "x", Image{})
	if err != nil || res.Sources[0].Status != "no_match" || res.Combined != nil {
		t.Fatalf("%+v %v", res, err)
	}
}

func parseIP(s string) net.IP { return net.ParseIP(s) }
