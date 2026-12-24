package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Pelican answers an attached mount that is attached again with an error 500.
func TestPelicanMountIsAttachedOnce(t *testing.T) {
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			w.Write([]byte(`{}`))
			return
		}
		w.Write([]byte(`{"object":"list","data":[{"object":"server","attributes":{"id":1}}]}`))
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL, AppKey: "k", Kind: Pelican}
	for id, want := range map[int]int{1: 0, 2: 1} {
		posts = 0
		if err := c.AttachServerMounts(context.Background(), id, []int{7}); err != nil || posts != want {
			t.Errorf("server %d: %d attach call(s), %v; want %d", id, posts, err, want)
		}
	}
}
