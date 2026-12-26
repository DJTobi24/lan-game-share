package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeGitHub(tag string, exe []byte, sum string) http.Handler {
	if sum == "" {
		sum = fmt.Sprintf("%x", sha256.Sum256(exe))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + repo + "/releases/latest":
			fmt.Fprintf(w, `{"tag_name":%q}`, tag)
		case "/" + repo + "/releases/download/" + tag + "/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s  %s\n", sum, exeName)
		case "/" + repo + "/releases/download/" + tag + "/" + exeName:
			w.Write(exe)
		default:
			http.NotFound(w, r)
		}
	})
}

func useGitHub(t *testing.T, h http.Handler) {
	s := httptest.NewServer(h)
	a, b := ghAPI, ghWeb
	ghAPI, ghWeb = s.URL, s.URL
	t.Cleanup(func() { s.Close(); ghAPI, ghWeb = a, b })
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.1.2", "0.1.1", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.9.0", true}, {"0.1.1", "0.1.1", false},
		{"0.1.0", "0.1.1", false}, {"", "0.1.1", false}, {"9.9.9-beta", "0.1.1", false}, {"../../x", "0.1.1", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%q, %q)", c.a, c.b)
		}
	}
}

func TestUpdateFetch(t *testing.T) {
	ctx := context.Background()
	useGitHub(t, fakeGitHub("v99.0.0", []byte("neu"), ""))
	var u updater
	must(t, u.check(ctx))
	if i := u.info(); !i.Available || i.Latest != "99.0.0" {
		t.Fatalf("%+v", i)
	}
	b, err := u.fetch(ctx)
	must(t, err)
	p := filepath.Join(t.TempDir(), "x.exe")
	write(t, p, []byte("alt"))
	must(t, swap(ctx, p, b))
	if g, _ := os.ReadFile(p); string(g) != "neu" {
		t.Fatal(string(g))
	}
	if g, _ := os.ReadFile(p + ".alt"); string(g) != "alt" {
		t.Fatal(string(g))
	}
}

func TestUpdateRejected(t *testing.T) {
	ctx := context.Background()
	useGitHub(t, fakeGitHub("v99.0.0", []byte("manipuliert"), strings.Repeat("0", 64)))
	var u updater
	must(t, u.check(ctx))
	if _, err := u.fetch(ctx); err == nil {
		t.Fatal("falsche Prüfsumme angenommen")
	}
	useGitHub(t, fakeGitHub("v1/../../boese", nil, ""))
	var v updater
	v.check(ctx)
	if v.info().Available {
		t.Fatal("ungültige Version angenommen")
	}
}

func TestIconServed(t *testing.T) {
	a, err := newApp(Env{}, t.TempDir(), 1)
	must(t, err)
	u := &uiServer{a: a, token: "x", host: "127.0.0.1:5"}
	r := httptest.NewRequest("GET", "/icon.png", nil)
	r.Host = u.host
	r.Header.Set("Cookie", "lgs=x")
	w := httptest.NewRecorder()
	u.handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "\x89PNG") {
		t.Fatal(w.Code)
	}
}
