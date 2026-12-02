package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/nsgo-dev/nsgo/core"
)

func merge(ctx context.Context, base, token string, files []core.File) ([]byte, error) {
	// Browser fetch buffers request bodies. Bound actual bytes, including multipart headers.
	const limit = 64 << 20
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, file := range files {
		if file.Size > int64(limit-body.Len()) {
			return nil, errors.New("请求超过 64 MiB")
		}
		part, err := form.CreateFormFile("files", file.Name)
		if err != nil {
			return nil, err
		}
		src, err := file.Open()
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(part, io.LimitReader(src, int64(limit-body.Len()+1)))
		src.Close()
		if err != nil {
			return nil, err
		}
		if body.Len() > limit {
			return nil, errors.New("请求超过 64 MiB")
		}
	}
	if err := form.Close(); err != nil {
		return nil, err
	}
	if body.Len() > limit {
		return nil, errors.New("请求超过 64 MiB")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/api/v1/tools/merge", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var e struct{ Error string }
		if json.NewDecoder(res.Body).Decode(&e) == nil && e.Error != "" {
			return nil, errors.New(e.Error)
		}
		return nil, fmt.Errorf("处理失败（HTTP %d）", res.StatusCode)
	}
	return io.ReadAll(res.Body)
}
