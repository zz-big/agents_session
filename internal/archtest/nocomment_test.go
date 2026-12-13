package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var copyrightNotice = regexp.MustCompile(`^// Copyright \(c\) \d{4} \S.*$`)

var goDirectivePrefixes = []string{"//go:", "//export ", "//line "}

var frontendDirectives = []string{"/* @vite-ignore */"}

type commentSyntax struct {
	line, block, regex, html bool
}

var commentSyntaxByExt = map[string]commentSyntax{
	".ts":   {line: true, block: true, regex: true},
	".tsx":  {line: true, block: true, regex: true},
	".js":   {line: true, block: true, regex: true},
	".mjs":  {line: true, block: true, regex: true},
	".c":    {line: true, block: true},
	".h":    {line: true, block: true},
	".css":  {block: true},
	".html": {html: true},
}

func TestNoCommentsInCode(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "frontend/dist" {
				return filepath.SkipDir
			}
			switch d.Name() {
			case ".git", ".idea", ".local", "node_modules", "build", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		_, other := commentSyntaxByExt[ext]
		if ext != ".go" && !other {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		var found []string
		if ext == ".go" {
			found = goCommentViolations(rel, src)
		} else {
			found = textCommentViolations(rel, string(src))
		}
		for _, v := range found {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no files checked")
	}
}

func goCommentViolations(name string, src []byte) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return []string{name + ": " + err.Error()}
	}
	cgoPreamble := map[*ast.CommentGroup]bool{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT || gd.Doc == nil {
			continue
		}
		for _, spec := range gd.Specs {
			if is, ok := spec.(*ast.ImportSpec); ok && is.Path.Value == `"C"` {
				cgoPreamble[gd.Doc] = true
			}
		}
	}
	var out []string
	for _, group := range f.Comments {
		if cgoPreamble[group] {
			continue
		}
		for _, c := range group.List {
			if allowedGoComment(c.Text) {
				continue
			}
			out = append(out, name+":"+strconv.Itoa(fset.Position(c.Pos()).Line)+": comment")
		}
	}
	return out
}

func allowedGoComment(text string) bool {
	for _, p := range goDirectivePrefixes {
		if strings.HasPrefix(text, p) {
			return true
		}
	}
	return copyrightNotice.MatchString(text)
}

func textCommentViolations(name, src string) []string {
	syntax := commentSyntaxByExt[filepath.Ext(name)]
	var out []string
	report := func(offset int, comment string) {
		if copyrightNotice.MatchString(comment) {
			return
		}
		for _, d := range frontendDirectives {
			if comment == d {
				return
			}
		}
		out = append(out, name+":"+strconv.Itoa(1+strings.Count(src[:offset], "\n"))+": comment")
	}
	if syntax.html {
		for i := strings.Index(src, "<!--"); i >= 0; {
			report(i, "<!--")
			next := strings.Index(src[i+4:], "<!--")
			if next < 0 {
				break
			}
			i += 4 + next
		}
		return out
	}
	scanComments(src, syntax, report)
	return out
}

var regexAfterKeyword = map[string]bool{
	"return": true, "typeof": true, "case": true, "do": true, "else": true, "in": true, "of": true,
	"new": true, "delete": true, "void": true, "throw": true, "yield": true, "await": true, "instanceof": true,
}

func scanComments(src string, syntax commentSyntax, report func(offset int, comment string)) {
	var templateDepth []int
	braceDepth := 0
	prev := byte(0)
	prevWord := ""
	regexAllowed := func() bool {
		if prevWord != "" {
			return regexAfterKeyword[prevWord]
		}
		return prev == 0 || strings.IndexByte("(,=:[!&|?{};+-*%<>~^", prev) >= 0
	}
	n := len(src)
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '\n' || c == ' ' || c == '\t' || c == '\r':
			i++
			continue
		case syntax.line && c == '/' && i+1 < n && src[i+1] == '/':
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = n - i
			}
			report(i, strings.TrimRight(src[i:i+end], "\r"))
			i += end
			continue
		case syntax.block && c == '/' && i+1 < n && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				report(i, src[i:])
				return
			}
			report(i, src[i:i+2+end+2])
			i += 2 + end + 2
			continue
		case c == '\'' || c == '"':
			i = skipQuoted(src, i, c)
		case syntax.regex && c == '`':
			i = skipTemplate(src, i+1, &templateDepth, braceDepth)
		case syntax.regex && c == '}' && len(templateDepth) > 0 && templateDepth[len(templateDepth)-1] == braceDepth:
			templateDepth = templateDepth[:len(templateDepth)-1]
			i = skipTemplate(src, i+1, &templateDepth, braceDepth)
		case syntax.regex && c == '/' && i > 0 && src[i-1] == '<':
			i++
		case syntax.regex && c == '/' && i+1 < n && src[i+1] == '>':
			i += 2
		case syntax.regex && c == '/' && regexAllowed():
			i = skipRegex(src, i+1)
		case isWordByte(c):
			j := i
			for j < n && isWordByte(src[j]) {
				j++
			}
			prevWord = src[i:j]
			prev = 'a'
			i = j
			continue
		default:
			if c == '{' {
				braceDepth++
			} else if c == '}' {
				braceDepth--
			}
			i++
		}
		prevWord = ""
		prev = c
	}
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func skipQuoted(src string, i int, quote byte) int {
	for i++; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case quote:
			return i + 1
		case '\n':
			return i
		}
	}
	return i
}

func skipTemplate(src string, i int, depth *[]int, braceDepth int) int {
	for ; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '`':
			return i + 1
		case '$':
			if i+1 < len(src) && src[i+1] == '{' {
				*depth = append(*depth, braceDepth)
				return i + 2
			}
		}
	}
	return i
}

func skipRegex(src string, i int) int {
	inClass := false
	for ; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return i + 1
			}
		case '\n':
			return i
		}
	}
	return i
}

func TestGoCommentCheckerAllowsOnlyDirectivesCgoAndCopyright(t *testing.T) {
	src := `//go:build darwin

// Copyright (c) 2026 Example LLC, MIT License.
package p

/*
#include "x.h"
*/
import "C"

// Doc comment.
type T int

//export callback
func callback() {}

func f() int {
	return 1 /* inline */
}
`
	got := goCommentViolations("p.go", []byte(src))
	want := []string{"p.go:11: comment", "p.go:18: comment"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFrontendCommentCheckerSkipsStringsRegexAndJSX(t *testing.T) {
	src := "// Copyright (c) 2026 Example Inc. See NOTICES.\n" +
		"const url = 'https://example.com/*x*/';\n" +
		"const tpl = `a // b ${f('/*')} c`;\n" +
		"const re = /^https?:\\/\\//i.test(url);\n" +
		"const half = total / 2 / 1;\n" +
		"const el = <a href=\"//x\">x</a>;\n" +
		"const self = <br />;\n" +
		"import(/* @vite-ignore */ path);\n" +
		"// real comment\n" +
		"const y = 1; /* trailing */\n" +
		"const nested = `${`inner // ${x}`} // still text`;\n" +
		"{/* jsx comment */}\n"
	got := textCommentViolations("x.tsx", src)
	want := []string{"x.tsx:9: comment", "x.tsx:10: comment", "x.tsx:12: comment"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestStyleAndMarkupCommentCheckers(t *testing.T) {
	css := ".a { background: url(https://example.com/x.png); }\n/* note */\n.b { content: '/*'; }\n"
	if got := textCommentViolations("a.css", css); strings.Join(got, ",") != "a.css:2: comment" {
		t.Fatalf("css: %v", got)
	}
	html := "<div>\n<!-- note -->\n</div>\n"
	if got := textCommentViolations("a.html", html); strings.Join(got, ",") != "a.html:2: comment" {
		t.Fatalf("html: %v", got)
	}
}
