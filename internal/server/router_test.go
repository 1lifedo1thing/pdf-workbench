package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func upload(t *testing.T, url, token string, files ...[]byte) *http.Response {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	for _, data := range files {
		p, err := form.CreateFormFile("files", "same.pdf")
		if err != nil {
			t.Fatal(err)
		}
		p.Write(data)
	}
	form.Close()
	req, err := http.NewRequest("POST", url+"/api/v1/tools/merge", &b)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestMerge(t *testing.T) {
	ctx := context.Background()
	read := func(name string) []byte {
		data, err := os.ReadFile("../../testdata/" + name + ".pdf")
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	a, b := read("A"), read("B")
	var encrypted bytes.Buffer
	if err := api.Encrypt(ctx, bytes.NewReader(a), &encrypted, model.NewAESConfiguration("secret", "owner", 128)); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"private", "local"} {
		t.Run(mode, func(t *testing.T) {
			scratch := t.TempDir()
			var url, token string
			if mode == "private" {
				s := httptest.NewServer(Router(scratch, "", nil))
				defer s.Close()
				url = s.URL
			} else {
				t.Setenv("XDG_CACHE_HOME", scratch)
				s, err := StartLocal(scratch)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				url, token = s.URL, s.Token
				if r := upload(t, url, "wrong", a, b); r.StatusCode != 401 {
					t.Fatal(r.Status)
				}
			}
			for _, tc := range []struct {
				inputs [][]byte
				code   int
			}{{[][]byte{b, a}, 200}, {[][]byte{a}, 400}, {[][]byte{a, []byte("invalid")}, 422}, {[][]byte{a, encrypted.Bytes()}, 422}} {
				res := upload(t, url, token, tc.inputs...)
				data, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err)
				}
				if res.StatusCode != tc.code {
					t.Fatalf("status %d, want %d: %.180s", res.StatusCode, tc.code, data)
				}
				if res.StatusCode == 200 {
					dims, err := api.PageDims(ctx, bytes.NewReader(data), nil)
					if err != nil || len(dims) != 2 || dims[0].Width != 400 || dims[1].Width != 300 {
						t.Fatalf("page order %v, %v", dims, err)
					}
				}
			}
		})
	}
}

func TestLocalLifecycle(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	for range 2 {
		s, err := StartLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		if res, err := http.Get(s.URL); err == nil {
			res.Body.Close()
			t.Fatal("listener remained open")
		}
	}
}

// Pipe two unfinished uploads to hold both slots without buffering large files.
func TestConcurrencyAndCleanup(t *testing.T) {
	scratch := t.TempDir()
	handler := Router(scratch, "", nil)
	var writers []*io.PipeWriter
	var results []chan int
	for range 2 {
		reader, writer := io.Pipe()
		done := make(chan int, 1)
		writers = append(writers, writer)
		results = append(results, done)
		req := httptest.NewRequest("POST", "/api/v1/tools/merge", reader)
		req.Header.Set("Content-Type", "multipart/form-data; boundary=pdf")
		go func() { w := httptest.NewRecorder(); handler.ServeHTTP(w, req); done <- w.Code }()
		if _, err := io.WriteString(writer, "--pdf\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/tools/merge", nil))
	if w.Code != 429 {
		t.Fatalf("expected busy response, got %d", w.Code)
	}
	for i, writer := range writers {
		writer.Close()
		<-results[i]
	}
	if files, err := os.ReadDir(scratch); err != nil || len(files) > 0 {
		t.Fatalf("scratch: %v %v", files, err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestOversizedUpload(t *testing.T) {
	scratch := t.TempDir()
	body := io.MultiReader(bytes.NewBufferString("--pdf\r\nContent-Disposition: form-data; name=\"files\"; filename=\"a.pdf\"\r\n\r\n"), io.LimitReader(zeros{}, MaxUpload+1))
	req := httptest.NewRequest("POST", "/api/v1/tools/merge", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=pdf")
	w := httptest.NewRecorder()
	Router(scratch, "", nil).ServeHTTP(w, req)
	if w.Code != 413 {
		t.Fatalf("expected 413, got %d", w.Code)
	}
	if files, err := os.ReadDir(scratch); err != nil || len(files) > 0 {
		t.Fatalf("scratch: %v %v", files, err)
	}
}
