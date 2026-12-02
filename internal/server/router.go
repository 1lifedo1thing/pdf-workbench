package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"pdfworkbench/internal/catalog"
	"pdfworkbench/internal/document"
)

const MaxUpload = 64 << 20
const MaxFiles = 32

func Router(scratch, token string, web http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				if token != "" && subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
					fail(w, 401, "本地会话无效")
					return
				}
				next.ServeHTTP(w, req)
			})
		})
		r.Get("/tools", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write(catalog.JSON)
		})
		slots := make(chan struct{}, 2)
		r.Post("/tools/merge", func(w http.ResponseWriter, r *http.Request) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				fail(w, 429, "正在处理其他文件，请稍后重试")
				return
			}
			mergeFiles(w, r, scratch)
		})
	})
	if web != nil {
		r.Handle("/*", web)
	}
	return r
}

func mergeFiles(w http.ResponseWriter, r *http.Request, scratch string) {
	if r.ContentLength > MaxUpload {
		fail(w, http.StatusRequestEntityTooLarge, "请求超过 64 MiB")
		return
	}
	dir, err := os.MkdirTemp(scratch, "pdfworkbench-")
	if err != nil {
		fail(w, 500, "无法创建工作目录")
		return
	}
	defer os.RemoveAll(dir)
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload)
	parts, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "请选择 PDF 文件")
		return
	}
	var paths []string
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			uploadError(w, err)
			return
		}
		if part.FormName() != "files" || part.FileName() == "" || len(paths) >= MaxFiles {
			fail(w, 400, "请使用 files 字段，最多选择 32 个文件")
			return
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.pdf", len(paths)))
		file, err := os.Create(path)
		if err != nil {
			fail(w, 500, "无法创建工作文件")
			return
		}
		_, err = io.Copy(file, part)
		closeErr := file.Close()
		if err != nil {
			uploadError(w, err)
			return
		}
		if closeErr != nil {
			fail(w, 500, "无法保存工作文件")
			return
		}
		paths = append(paths, path)
	}
	if len(paths) < 2 {
		fail(w, 400, "请至少选择两个 PDF")
		return
	}
	out := filepath.Join(dir, "merged.pdf")
	if err := document.Merge(r.Context(), paths, out); err != nil {
		fail(w, 422, "无法合并，请确认 PDF 完整且已解除密码保护")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="merged.pdf"`)
	http.ServeFile(w, r, out)
}

func fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
func uploadError(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		fail(w, 413, "请求超过 64 MiB")
		return
	}
	fail(w, 400, "读取上传文件失败")
}
