package viewer

import (
	"strings"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/tchcd/rex-sidebars/internal/ui"
)

const highlightTimeout = 10 * time.Second

func highlight(name string, lines []line) <-chan [][]span {
	done := make(chan [][]span, 1)
	go func() {
		var spans [][]span
		defer func() {
			if recover() != nil { // chroma reports a broken lexer by a panic
				spans = nil
			}
			done <- spans
		}()
		spans = colorize(name, lines, time.Now().Add(highlightTimeout))
	}()
	return done
}

func colorize(name string, lines []line, deadline time.Time) [][]span {
	lexer := lexers.Match(name)
	if lexer == nil {
		return nil
	}
	var text strings.Builder
	for _, l := range lines {
		text.WriteString(l.text)
		text.WriteByte('\n')
	}
	next, err := lexer.Tokenise(nil, text.String())
	if err != nil {
		return nil
	}
	var tokens []chroma.Token
	for token := next(); token != chroma.EOF; token = next() {
		if time.Now().After(deadline) {
			return nil
		}
		tokens = append(tokens, token)
	}

	spans := make([][]span, len(lines))
	for i, tokens := range chroma.SplitTokensIntoLines(tokens) {
		if i < len(lines) {
			spans[i] = lineSpans(lines[i].text, tokens)
		}
	}
	return spans
}

func lineSpans(text string, tokens []chroma.Token) []span {
	var spans []span
	at := 0
	for _, token := range tokens {
		value := strings.TrimSuffix(token.Value, "\n")
		if !strings.HasPrefix(text[at:], value) {
			return nil
		}
		at += len(value)
		style := tokenStyle(token.Type)
		if n := len(spans); n > 0 && spans[n-1].style == style {
			spans[n-1].end = at
		} else {
			spans = append(spans, span{end: at, style: style})
		}
	}
	if at != len(text) {
		return nil
	}
	return spans
}

func tokenStyle(t chroma.TokenType) ui.Style {
	switch t {
	case chroma.KeywordType, chroma.NameBuiltin, chroma.NameBuiltinPseudo, chroma.NameClass, chroma.NameAttribute:
		return ui.Cyan
	case chroma.KeywordConstant, chroma.NameConstant:
		return ui.Yellow
	case chroma.NameTag, chroma.NameNamespace:
		return ui.Blue
	case chroma.NameDecorator:
		return ui.Magenta
	case chroma.GenericHeading, chroma.GenericSubheading:
		return ui.Bold.With(ui.Blue)
	case chroma.GenericStrong:
		return ui.Bold
	case chroma.GenericDeleted:
		return ui.Red
	case chroma.GenericInserted:
		return ui.Green
	}
	switch {
	case t.InSubCategory(chroma.CommentPreproc):
		return ui.Magenta
	case t.InCategory(chroma.Comment):
		return ui.Gray
	case t.InCategory(chroma.Keyword):
		return ui.Magenta
	case t.InSubCategory(chroma.LiteralString):
		return ui.Green
	case t.InSubCategory(chroma.LiteralNumber):
		return ui.Yellow
	case t.InSubCategory(chroma.NameFunction):
		return ui.Blue
	default:
		return ui.Plain
	}
}
