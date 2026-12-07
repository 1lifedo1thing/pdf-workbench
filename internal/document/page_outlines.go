package document

import (
	"context"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type pageOutline struct {
	attributes types.Dict
	dest       pageDestination
	closed     bool
	children   []pageOutline
}

func readPageOutlines(ctx context.Context, doc *model.Context, pages map[types.IndirectRef]int, names map[string]pageDestination) ([]pageOutline, error) {
	root, err := doc.DereferenceDict(doc.RootDict["Outlines"])
	if err != nil || root == nil {
		return nil, err
	}
	seen := make(map[types.IndirectRef]bool)
	return readOutlineLevel(ctx, doc, root.IndirectRefEntry("First"), pages, names, seen, 0)
}

func readOutlineLevel(ctx context.Context, doc *model.Context, first *types.IndirectRef, pages map[types.IndirectRef]int, names map[string]pageDestination, seen map[types.IndirectRef]bool, depth int) ([]pageOutline, error) {
	// pdfcpu validates the tree before this walk. Bound our recursion as well.
	if first != nil {
		if err := doc.CheckRecursionDepth("page export outline", depth); err != nil {
			return nil, err
		}
	}
	var outlines []pageOutline
	for ref := first; ref != nil; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[*ref] {
			return nil, fmt.Errorf("%w: repeated outline object %v", ErrInvalidPDF, *ref)
		}
		seen[*ref] = true
		item, err := doc.DereferenceDict(*ref)
		if err != nil {
			return nil, err
		}
		if item == nil {
			break
		}
		outline, err := readOutlineItem(doc, item, pages, names)
		if err != nil {
			return nil, err
		}
		outline.children, err = readOutlineLevel(ctx, doc, item.IndirectRefEntry("First"), pages, names, seen, depth+1)
		if err != nil {
			return nil, err
		}
		outlines = append(outlines, outline)
		ref = item.IndirectRefEntry("Next")
	}
	return outlines, nil
}

func readOutlineItem(doc *model.Context, item types.Dict, pages map[types.IndirectRef]int, names map[string]pageDestination) (pageOutline, error) {
	outline := pageOutline{attributes: types.NewDict()}
	for _, key := range []string{"Title", "F"} {
		value, err := doc.Dereference(item[key])
		if err != nil {
			return outline, err
		}
		if value != nil {
			outline.attributes[key] = value
		}
	}
	color, err := doc.DereferenceArray(item["C"])
	if err != nil {
		return outline, err
	}
	if len(color) != 0 {
		values := make(types.Array, len(color))
		for i, value := range color {
			values[i], err = doc.Dereference(value)
			if err != nil {
				return outline, err
			}
		}
		outline.attributes["C"] = values
	}
	if count := item.IntEntry("Count"); count != nil {
		outline.closed = *count < 0
	}
	dict, key, err := localDestinationEntry(doc, item)
	if err != nil {
		return outline, err
	}
	if key != "" {
		outline.dest, err = readPageDestination(doc, dict[key], pages, names)
		return outline, err
	}
	action, err := doc.DereferenceDict(item["A"])
	if err != nil || action == nil {
		return outline, err
	}
	kind, _, err := doc.DereferenceNameEntry(action, "S")
	if err != nil || kind == nil || kind.Value() != "URI" {
		return outline, err
	}
	uri, err := doc.Dereference(action["URI"])
	if err != nil || uri == nil {
		return outline, err
	}
	newAction := types.Dict{"S": types.Name("URI"), "URI": uri}
	isMap, err := doc.Dereference(action["IsMap"])
	if err != nil {
		return outline, err
	}
	if value, ok := isMap.(types.Boolean); ok {
		newAction["IsMap"] = value
	}
	outline.attributes["A"] = newAction
	return outline, nil
}

func writePageOutlines(ctx context.Context, doc *model.Context, outlines []pageOutline, targets map[int]types.IndirectRef) error {
	if len(outlines) == 0 {
		return nil
	}
	root := types.Dict{"Type": types.Name("Outlines")}
	ref, err := doc.IndRefForNewObject(root)
	if err != nil {
		return err
	}
	count, err := writeOutlineLevel(ctx, doc, root, *ref, outlines, targets)
	if err != nil {
		return err
	}
	if count != 0 {
		root["Count"] = types.Integer(count)
		doc.RootDict["Outlines"] = *ref
	}
	return nil
}

func writeOutlineLevel(ctx context.Context, doc *model.Context, parent types.Dict, parentRef types.IndirectRef, outlines []pageOutline, targets map[int]types.IndirectRef) (int, error) {
	var previous types.Dict
	var previousRef types.IndirectRef
	visible := 0
	for _, outline := range outlines {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		item := outline.attributes.Clone().(types.Dict)
		target := outline.dest.array(targets)
		if target == nil && item["A"] == nil && len(outline.children) == 0 {
			continue
		}
		item["Parent"] = parentRef
		ref, err := doc.IndRefForNewObject(item)
		if err != nil {
			return 0, err
		}
		children, err := writeOutlineLevel(ctx, doc, item, *ref, outline.children, targets)
		if err != nil {
			return 0, err
		}
		if target == nil && item["A"] == nil && children == 0 {
			continue
		}
		if target != nil {
			item["Dest"] = target
		}
		if children != 0 {
			if outline.closed {
				item["Count"] = types.Integer(-children)
			} else {
				item["Count"] = types.Integer(children)
				visible += children
			}
		}
		if previous == nil {
			parent["First"] = *ref
		} else {
			previous["Next"] = *ref
			item["Prev"] = previousRef
		}
		parent["Last"] = *ref
		previous, previousRef = item, *ref
		visible++
	}
	return visible, nil
}
