package document

import (
	"context"
	"fmt"
	"maps"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// A nil plan means the action and its successors contain no local jump.
type linkAction struct {
	source types.Dict
	dest   pageDestination
	next   []*linkAction
}

type linkActionReader struct {
	doc   *model.Context
	pages map[types.IndirectRef]int
	names map[string]pageDestination
	cache map[types.IndirectRef]*linkAction
}

func (r *linkActionReader) read(ctx context.Context, value types.Object, depth int) (*linkAction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ref, indirect := value.(types.IndirectRef)
	if action, cached := r.cache[ref]; indirect && cached {
		return action, nil
	}
	if err := r.doc.CheckRecursionDepth("page link action", depth); err != nil {
		return nil, err
	}
	dict, err := r.doc.DereferenceDict(value)
	if err != nil || dict == nil {
		return nil, err
	}
	kind, _, err := r.doc.DereferenceNameEntry(dict, "S")
	if err != nil {
		return nil, err
	}
	var plan linkAction
	if kind != nil && kind.Value() == "GoTo" {
		plan.source = dict
		plan.dest, err = readPageDestination(r.doc, dict["D"], r.pages, r.names)
		if err != nil {
			return nil, err
		}
	}
	next, _, err := actionSuccessors(r.doc, dict["Next"])
	if err != nil {
		return nil, err
	}
	plan.next = make([]*linkAction, len(next))
	needed := plan.source != nil
	for i, successor := range next {
		plan.next[i], err = r.read(ctx, successor, depth+1)
		if err != nil {
			return nil, err
		}
		needed = needed || plan.next[i] != nil
	}
	var action *linkAction
	if needed {
		action = &plan
	}
	if indirect {
		r.cache[ref] = action
	}
	return action, nil
}

func (a *linkAction) detach(ctx context.Context, seen map[*linkAction]bool, remove func(types.Dict, string)) error {
	if a == nil || seen[a] {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	seen[a] = true
	if a.source != nil {
		remove(a.source, "D")
	}
	for _, next := range a.next {
		if err := next.detach(ctx, seen, remove); err != nil {
			return err
		}
	}
	return nil
}

type linkActionWriter struct {
	doc     *model.Context
	targets map[int]types.IndirectRef
	cache   map[types.IndirectRef]types.Object
}

func (w *linkActionWriter) remap(ctx context.Context, value types.Object, plan *linkAction) (types.Object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if plan == nil {
		return value, nil
	}
	ref, indirect := value.(types.IndirectRef)
	if action, cached := w.cache[ref]; indirect && cached {
		return action, nil
	}
	dict, err := w.doc.DereferenceDict(value)
	if err != nil {
		return nil, err
	}
	if dict == nil {
		return nil, fmt.Errorf("%w: missing copied link action", ErrInvalidPDF)
	}
	next, array, err := actionSuccessors(w.doc, dict["Next"])
	if err != nil {
		return nil, err
	}
	if len(next) != len(plan.next) {
		return nil, fmt.Errorf("%w: copied link action chain changed length", ErrInvalidPDF)
	}
	var successors types.Array
	for i, successor := range next {
		action, err := w.remap(ctx, successor, plan.next[i])
		if err != nil {
			return nil, err
		}
		if action != nil {
			successors = append(successors, action)
		}
	}

	if plan.source != nil {
		target := plan.dest.array(w.targets)
		if target == nil {
			action, err := w.promote(successors)
			if indirect && err == nil {
				w.cache[ref] = action
			}
			return action, err
		}
		dict["D"] = target
	}
	if len(successors) == 0 {
		dict.Delete("Next")
	} else if array || len(successors) > 1 {
		dict["Next"] = successors
	} else {
		dict["Next"] = successors[0]
	}
	if indirect {
		w.cache[ref] = value
	}
	return value, nil
}

// Keep the successors of a removed GoTo as a single action. An indirect
// replacement can be reused if other branches reference the same GoTo.
func (w *linkActionWriter) promote(successors types.Array) (types.Object, error) {
	switch len(successors) {
	case 0:
		return nil, nil
	case 1:
		return successors[0], nil
	}
	first, err := w.doc.DereferenceDict(successors[0])
	if err != nil {
		return nil, err
	}
	if first == nil {
		return nil, fmt.Errorf("%w: missing copied link action", ErrInvalidPDF)
	}
	next, _, err := actionSuccessors(w.doc, first["Next"])
	if err != nil {
		return nil, err
	}
	root := maps.Clone(first)
	root["Next"] = append(append(types.Array(nil), next...), successors[1:]...)
	ref, err := w.doc.IndRefForNewObject(root)
	if err != nil {
		return nil, err
	}
	return *ref, nil
}

func actionSuccessors(doc *model.Context, value types.Object) (types.Array, bool, error) {
	resolved, err := doc.Dereference(value)
	if err != nil {
		return nil, false, err
	}
	switch next := resolved.(type) {
	case nil:
		return nil, false, nil
	case types.Dict:
		return types.Array{value}, false, nil
	case types.Array:
		return next, true, nil
	default:
		return nil, false, fmt.Errorf("%w: invalid link action chain", ErrInvalidPDF)
	}
}
