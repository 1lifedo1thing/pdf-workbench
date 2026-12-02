package document

import (
	"context"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() { api.DisableConfigDir() }

// Merge preserves the caller's file and page order.
func Merge(ctx context.Context, inputs []string, output string) error {
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	return api.MergeCreateFile(ctx, inputs, output, false, conf)
}
