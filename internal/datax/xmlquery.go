package datax

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
)

// QueryXML selects from an XML document with an XPath 1.0 expression. An
// element matches as its XML, an attribute or a text node as its text, and
// an expression that gives a number, text or true/false as one match. The
// document passes parseXML's checks first (UTF-8, no DTD entities, the
// depth limit) before xmlquery reads it.
func QueryXML(b []byte, query string) (matches []string, err error) {
	if _, err := parseXML(b); err != nil {
		return nil, err
	}
	// The xpath package panics on a few malformed expressions.
	defer func() {
		if r := recover(); r != nil {
			matches, err = nil, fmt.Errorf("%w: %v", ErrQuery, r)
		}
	}()
	expr, err := xpath.Compile(query)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrQuery, err)
	}
	doc, err := xmlquery.ParseWithOptions(bytes.NewReader(b), xmlquery.ParserOptions{Decoder: &xmlquery.DecoderOptions{Strict: true}})
	if err != nil {
		return nil, &SyntaxError{Msg: err.Error()}
	}
	switch r := expr.Evaluate(xmlquery.CreateXPathNavigator(doc)).(type) {
	case *xpath.NodeIterator:
		matches = []string{}
		for r.MoveNext() {
			nav, ok := r.Current().(*xmlquery.NodeNavigator)
			if !ok {
				continue
			}
			if nav.NodeType() == xpath.AttributeNode {
				matches = append(matches, nav.Value())
				continue
			}
			n := nav.Current()
			if n.Type == xmlquery.ElementNode {
				matches = append(matches, n.OutputXML(true))
			} else {
				matches = append(matches, n.InnerText())
			}
		}
		return matches, nil
	case float64:
		return []string{strconv.FormatFloat(r, 'f', -1, 64)}, nil
	case string:
		return []string{r}, nil
	case bool:
		return []string{strconv.FormatBool(r)}, nil
	default:
		return nil, fmt.Errorf("%w: the expression gives a %T", ErrQuery, r)
	}
}
