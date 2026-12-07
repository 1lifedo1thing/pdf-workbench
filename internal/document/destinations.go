package document

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func namedDestinations(ctx context.Context, doc *model.Context) (map[string]types.Object, error) {
	names := make(map[string]types.Object, len(doc.Dests))
	maps.Copy(names, doc.Dests)
	if tree := doc.Names["Dests"]; tree != nil {
		if err := tree.Process(ctx, doc.XRefTable, func(_ *model.XRefTable, name string, value *types.Object) error {
			names[name] = *value
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return names, ctx.Err()
}

// PDF text strings use UTF-16 when the name cannot be written as ASCII.
func destinationNameBytes(name string) string {
	if utf8.ValidString(name) && utf8.RuneCountInString(name) != len(name) {
		return types.EncodeUTF16String(name)
	}
	return name
}

func setNamedDestinations(ctx context.Context, doc *model.Context, names map[string]types.Object) error {
	if len(names) == 0 {
		return ctx.Err()
	}
	if err := doc.LocateNameTree("Dests", true); err != nil {
		return err
	}
	tree := &model.Node{D: types.NewDict()}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if err := tree.Add(ctx, doc.XRefTable, destinationNameBytes(name), names[name], nil, nil); err != nil {
			return err
		}
	}
	doc.Names["Dests"] = tree
	return ctx.Err()
}

// Resolve collisions before pdfcpu combines the name trees. This also keeps
// destinations that have no references within their source document.
func prepareMergeDestinations(ctx context.Context, doc *model.Context, used map[string]bool) error {
	names, err := namedDestinations(ctx, doc)
	if err != nil || len(names) == 0 {
		return err
	}
	rebuild := doc.RootDict["Dests"] != nil
	renames := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !used[name] {
			used[name] = true
			continue
		}
		var replacement string
		for n := 2; ; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			replacement = fmt.Sprintf("%s (%d)", name, n)
			if _, exists := names[replacement]; !exists && !used[replacement] {
				break
			}
		}
		renames[replacement] = name
		names[replacement] = names[name]
		delete(names, name)
		used[replacement] = true
		rebuild = true
	}
	if !rebuild {
		return nil
	}
	for name := range names {
		original := name
		if old, ok := renames[name]; ok {
			original = old
		}
		if err := renameDestinationReferences(ctx, doc, original, name); err != nil {
			return err
		}
	}
	doc.RootDict.Delete("Dests")
	doc.Dests = nil
	return setNamedDestinations(ctx, doc, names)
}

func renameDestinationReferences(ctx context.Context, doc *model.Context, old, replacement string) error {
	for _, dict := range doc.NameRefs["Dests"][old] {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := "Dest"
		if dict["S"] != nil {
			action, _, err := doc.DereferenceNameEntry(dict, "S")
			if err != nil {
				return err
			}
			if action == nil || action.Value() != "GoTo" {
				continue
			}
			key = "D"
		}
		name, err := doc.DestName(dict[key])
		if err != nil {
			return err
		}
		if name == old {
			dict[key] = types.NewHexLiteral([]byte(destinationNameBytes(replacement)))
		}
	}
	return nil
}
