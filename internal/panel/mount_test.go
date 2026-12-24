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

// Pterodactyl 2 does the same, and lists the mounts a server doesn't have too.
func TestPterodactyl2MountIsAttachedOnce(t *testing.T) {
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/admin/servers/1/mounts" {
			t.Errorf("asked %s", r.URL.Path)
		}
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Write([]byte(`{"object":"list","data":[{"object":"mount","attributes":{"id":7,"mounted":true}},{"object":"mount","attributes":{"id":8,"mounted":false}}]}`))
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL, ClientKey: "k", Kind: Pterodactyl2}
	for mount, want := range map[int]int{7: 0, 8: 1} {
		posts = 0
		if err := c.AttachServerMounts(context.Background(), 1, []int{mount}); err != nil || posts != want {
			t.Errorf("mount %d: %d attach call(s), %v; want %d", mount, posts, err, want)
		}
	}
}
