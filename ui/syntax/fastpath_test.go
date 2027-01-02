package syntax

import (
	"slices"
	"strings"
	"testing"
)

// tokenizeSlowRef runs only the canonical slow-path state machine (code,
// inString, inComment) so tests can prove tokenizeFast / tokenizeAt produce
// identical tokens and states for every language and edge case.
func (lx *lexer) tokenizeSlowRef(line string, base int, state uint64, tokens []Token) ([]Token, uint64) {
	n := len(line)
	mode := int(state & 0xff)
	depth := int(state >> 8 & 0xff)
	stack := state >> 16 & 0xffffff
	if n == 0 {
		if mode >= lexModeString && !lx.strings[mode-lexModeString].multiline {
			mode = 0
			stack = 0
		}
		return tokens, uint64(mode) | uint64(depth&0xff)<<8 | stack<<16
	}
	toks := tokens
	prevDot := false
	regexOK := true
	for i := 0; i < n; {
		i, toks, mode, depth, stack, prevDot, regexOK = lx.stepSlow(line, base, i, toks, mode, depth, stack, prevDot, regexOK)
	}
	if mode >= lexModeString && !lx.strings[mode-lexModeString].multiline {
		mode = 0
		stack = 0
	}
	return toks, uint64(mode) | uint64(depth&0xff)<<8 | stack<<16
}

func TestLexerFastPathMatchesSlowPath(t *testing.T) {
	corpus := []string{
		"",
		"   \t\r\f  ",
		"foo bar_baz _x X123 CamelCase CONST_VAL fn() obj.prop.call(1, 2.5, .5, 0x1f_a, 1e-3, 0x1p+2)",
		`"" "abc" "a\nb\t\"\\" "unclosed` + "\x00" + ` "utf8\日" '\n' 'a' '🦀' 'static 'r#async`,
		"`raw` `multi",
		"line raw`",
		"// line comment",
		"/* block */ a +/* cmt */b a+// cmt",
		"/* multi",
		"/* nested */ still",
		"*/ after",
		"# hash comment",
		"#include <stdio.h>",
		"@decorator.foo $var ${var} $1 $@",
		`f"hi {x+1}" r"raw\n" b"bytes" r#"rust"# R"(r raw)"`,
		"SELECT id, COUNT(*) FROM users WHERE Name = 'O''Brien' AND active = TRUE -- sql",
		"a.b.c = 1; a.b == 2; foo: bar; foo::bar; macro!(x);",
		"const re = /abc[\\/]/gi; const d = a / b / c; const s = `x${{a: 1}}y`;",
		"foo日本語 bar_é 変数 := 1",
		"if else for return true false nil int string error",
	}

	checkLexer := func(t *testing.T, name string, lx *lexer) {
		t.Helper()
		// Exercise both zero-capacity (mid-line slice growth) and reused capacity,
		// as well as a non-zero base offset matching embedded <script> tokenization.
		for _, tc := range []struct {
			label string
			base  int
			fresh bool
		}{
			{"reuse", 0, false},
			{"fresh-cap0", 0, true},
			{"base-offset", 12, false},
		} {
			var sFast, sRef uint64
			var tFast, tRef []Token
			for i, line := range corpus {
				if tc.fresh {
					tFast, tRef = nil, nil
				} else {
					tFast, tRef = tFast[:0], tRef[:0]
				}
				if tc.base > 0 {
					prefix := Token{End: tc.base, Kind: TokenPunctuation}
					tFast = append(tFast, prefix)
					tRef = append(tRef, prefix)
				}
				tFast, sFast = lx.tokenizeAt(line, tc.base, sFast, tFast)
				tRef, sRef = lx.tokenizeSlowRef(line, tc.base, sRef, tRef)
				if sFast != sRef || !slices.Equal(tFast, tRef) {
					t.Fatalf("%s (%s) line %d %q:\n fast state=%#x toks=%v\n  ref state=%#x toks=%v",
						name, tc.label, i, line, sFast, tFast, sRef, tRef)
				}
			}
		}
	}

	for _, l := range Languages() {
		switch tk := l.Tokenizer.(type) {
		case *lexer:
			checkLexer(t, l.Name, tk)
		case *jsonLexer:
			checkLexer(t, l.Name, &tk.lexer)
		case *tomlLexer:
			checkLexer(t, l.Name, &tk.lexer)
		case *hclLexer:
			checkLexer(t, l.Name, &tk.lexer)
		case *templateLexer:
			if lx, ok := tk.code.(*lexer); ok {
				checkLexer(t, l.Name+"/code", lx)
			}
		}
	}

	// Custom NewLexer edge cases: FoldCase with mixed-case map keys, backslash
	// string delimiter, overlapping comment/operator prefixes, non-ASCII keywords.
	customRules := []struct {
		name  string
		rules LexerRules
	}{
		{
			name: "foldcase-mixed-keys",
			rules: LexerRules{
				FoldCase:     true,
				LineComments: []string{"--"},
				Words: map[string]TokenKind{
					"select": TokenKeyword,
					"Select": TokenKeyword, // unreachable under strings.ToLower
					"from":   TokenKeyword,
					"über":   TokenKeyword,
				},
				Operators: "+-*/=",
			},
		},
		{
			name: "backslash-raw-and-slash-line",
			rules: LexerRules{
				LineComments: []string{"/"},
				Strings: []StringRule{
					{Open: `\`, Close: `\`},
					{Open: `"`, Close: `"`, Escape: '\\'},
					{Open: "'", Close: "'"},
				},
				Operators: "+-*/",
			},
		},
		{
			name: "slash-no-block-no-op",
			rules: LexerRules{
				LineComments: []string{"//"},
				Words:        map[string]TokenKind{"if": TokenKeyword},
				Operators:    "+-",
			},
		},
		{
			name: "keys-and-assignkeys",
			rules: LexerRules{
				Keys:         true,
				AssignKeys:   true,
				Calls:        true,
				CapitalTypes: true,
				IdentChars:   "-.",
				Operators:    "=:",
			},
		},
	}
	for _, tc := range customRules {
		tk, err := NewLexer(tc.rules)
		if err != nil {
			t.Fatalf("NewLexer(%s): %v", tc.name, err)
		}
		checkLexer(t, tc.name, tk.(*lexer))
	}
}

func TestMarkupFastPathsMatchFallback(t *testing.T) {
	lines := []string{
		`<!DOCTYPE html>`,
		`<div class="card {cls}" id='a{b}{c}' empty="{}" data-u="unclosed {d}`,
		`still in attr {e}" on:click={() => { return { k: 1 } }} {shorthand}/>`,
		`<p title="a {x +`,
		`y} b">Hello &amp; &#x20; &bad; <notTag <123> {count + 1}</p>`,
		`<!-- single --> <!-- multi`,
		`end --> <![CDATA[raw <tag>]]>`,
		`<script>if (a > 1) { run(` + "`x${{v: 1}}`" + `); /* cmt */ }</script>`,
		`<script lang="ts">const x: number = 1; // note</script>`,
		`<style>body.dark > a:hover { color: #ff00aa; width: 10px; --x: var(--y) !important; /* cmt */ }</style>`,
		`{#each items as item (item.id)}{:else}{@html raw}{/each}`,
		`<span class="{#if ok}a{/if}">ok</span>`,
		`</div>`,
	}

	for _, lang := range []string{"html", "svelte"} {
		fast := LanguageNamed(lang).Tokenizer.(*markupLexer)
		var scriptWrap, styleWrap, tsWrap Tokenizer
		if fast.script != nil {
			scriptWrap = TokenizerFunc(fast.script.Tokenize)
		}
		if fast.style != nil {
			styleWrap = TokenizerFunc(fast.style.Tokenize)
		}
		if fast.ts != nil {
			tsWrap = TokenizerFunc(fast.ts.Tokenize)
		}
		ref := &markupLexer{
			html:   fast.html,
			script: scriptWrap,
			style:  styleWrap,
			braces: fast.braces,
			ts:     tsWrap,
		}
		var sFast, sRef uint64
		var tFast, tRef []Token
		for i, line := range lines {
			tFast, sFast = fast.Tokenize(line, sFast, tFast[:0])
			tRef, sRef = ref.Tokenize(line, sRef, tRef[:0])
			if sFast != sRef || !slices.Equal(tFast, tRef) {
				t.Fatalf("%s line %d %q:\n fast state=%#x toks=%v\n  ref state=%#x toks=%v",
					lang, i, line, sFast, tFast, sRef, tRef)
			}
		}
	}
}

func TestMarkdownInlineStopTableMatchesSpecials(t *testing.T) {
	const specials = "\\`<[!*_~h|"
	for c := range 256 {
		want := strings.IndexByte(specials, byte(c)) >= 0
		if mdInlineStop[c] != want {
			t.Fatalf("mdInlineStop[%d] = %v, want %v", c, mdInlineStop[c], want)
		}
	}
}
