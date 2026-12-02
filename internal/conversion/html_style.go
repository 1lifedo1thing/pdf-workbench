package conversion

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"

	"pdfworkbench/internal/document/failure"
)

type cssProperties map[string]string

func styleDeclarations(source string) cssProperties {
	var props cssProperties
	for line := range strings.SplitSeq(source, ";") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(strings.ToLower(key))
		switch key {
		case "display", "page-break-before", "page-break-after", "break-before", "break-after", "font-size", "text-align":
			if props == nil {
				props = make(cssProperties)
			}
			props[key] = strings.TrimSpace(strings.ToLower(value))
		}
	}
	return props
}

func markupStyles(root *html.Node, localResource func(string) ([]byte, error)) (map[string]cssProperties, error) {
	rules := make(map[string]cssProperties)
	var readStyles func(*html.Node, int) error
	readStyles = func(node *html.Node, depth int) error {
		if depth > 256 {
			return failure.DocumentTooLarge
		}
		var source string
		switch {
		case node.Data == "style" && node.Type == html.ElementNode:
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					source += child.Data
				}
			}
		case node.Data == "link" && localResource != nil && strings.EqualFold(attribute(node, "rel"), "stylesheet"):
			data, err := localResource(attribute(node, "href"))
			if err != nil {
				return err
			}
			source = string(data)
		}
		if len(source) > 128<<10 {
			return failure.DocumentTooLarge
		}
		var uncommented strings.Builder
		for len(source) > 0 {
			before, comment, ok := strings.Cut(source, "/*")
			uncommented.WriteString(before)
			if !ok {
				break
			}
			_, after, _ := strings.Cut(comment, "*/")
			source = after
		}
		for rule := range strings.SplitSeq(uncommented.String(), "}") {
			selectors, body, ok := strings.Cut(rule, "{")
			if !ok {
				continue
			}
			props := styleDeclarations(body)
			if len(props) == 0 {
				continue
			}
			for selector := range strings.SplitSeq(selectors, ",") {
				selector = strings.TrimSpace(selector)
				if selector == "" || strings.ContainsFunc(selector, func(r rune) bool {
					return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune(".#-_", r)
				}) {
					continue
				}
				if rules[selector] == nil {
					if len(rules) >= 512 {
						return failure.DocumentTooLarge
					}
					rules[selector] = make(cssProperties)
				}
				for key, value := range props {
					rules[selector][key] = value
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := readStyles(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return rules, readStyles(root, 0)
}

func elementStyle(node *html.Node, rules map[string]cssProperties) cssProperties {
	if node.Type != html.ElementNode {
		return nil
	}
	var result cssProperties
	apply := func(props cssProperties) {
		for key, value := range props {
			if result == nil {
				result = make(cssProperties)
			}
			result[key] = value
		}
	}
	apply(rules[node.Data])
	for _, class := range strings.Fields(attribute(node, "class")) {
		apply(rules["."+class])
		apply(rules[node.Data+"."+class])
	}
	if id := attribute(node, "id"); id != "" {
		apply(rules["#"+id])
		apply(rules[node.Data+"#"+id])
	}
	apply(styleDeclarations(attribute(node, "style")))
	return result
}

func cssPoints(value string) (float64, bool) {
	for _, unit := range []struct {
		suffix string
		scale  float64
	}{
		{"pt", 1}, {"px", .75}, {"in", 72}, {"cm", 72 / 2.54}, {"mm", 72 / 25.4},
	} {
		if number, ok := strings.CutSuffix(value, unit.suffix); ok {
			v, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
			return v * unit.scale, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
		}
	}
	return 0, false
}
