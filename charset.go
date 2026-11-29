package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	digits = "0123456789"
	lower  = "abcdefghijklmnopqrstuvwxyz"
	upper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	punct  = " !\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
)

var presets = map[string]string{
	"digit": digits,
	"lower": lower,
	"upper": upper,
	"alpha": lower + upper,
	"alnum":  lower + upper + digits,
	"string": lower + upper + digits,
	"hex":   "0123456789abcdef",
	"punct": punct,
	"ascii": asciiPrintable(),
}

func asciiPrintable() string {
	b := make([]byte, 0, 95)
	for c := byte(0x20); c <= 0x7e; c++ {
		b = append(b, c)
	}
	return string(b)
}

func charsetNames() string {
	return "digit, lower, upper, alpha, alnum, string, hex, punct, ascii"
}

// parseCharset accepts a preset, a comma-separated list of presets, or a literal character set.
func parseCharset(spec string) ([][]byte, error) {
	if spec == "" {
		return nil, fmt.Errorf("字符集为空")
	}
	if strings.Contains(spec, ",") {
		var b strings.Builder
		for _, part := range strings.Split(spec, ",") {
			name := strings.TrimSpace(part)
			chars, ok := presets[name]
			if !ok {
				return nil, fmt.Errorf("%q 不是预设字符集（可用: %s）", name, charsetNames())
			}
			b.WriteString(chars)
		}
		return dedupeChars(b.String()), nil
	}
	if chars, ok := presets[spec]; ok {
		return dedupeChars(chars), nil
	}
	return dedupeChars(spec), nil
}

func dedupeChars(s string) [][]byte {
	seen := make(map[string]struct{}, utf8.RuneCountInString(s))
	out := make([][]byte, 0, len(seen))
	for _, r := range s {
		piece := string(r)
		if _, ok := seen[piece]; ok {
			continue
		}
		seen[piece] = struct{}{}
		out = append(out, []byte(piece))
	}
	return out
}

func maskTables() map[rune][][]byte {
	return map[rune][][]byte{
		'd': mustCharset("digit"),
		'l': mustCharset("lower"),
		'u': mustCharset("upper"),
		'h': mustCharset("hex"),
		's': mustCharset("punct"),
		'a': mustCharset("ascii"),
	}
}

func mustCharset(name string) [][]byte {
	cs, err := parseCharset(name)
	if err != nil {
		panic(err)
	}
	return cs
}

type slot struct {
	choices [][]byte
}

func parseMask(mask string) ([]slot, error) {
	if mask == "" {
		return nil, fmt.Errorf("掩码为空")
	}
	tables := maskTables()
	runes := []rune(mask)
	slots := make([]slot, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		if runes[i] != '?' {
			slots = append(slots, slot{choices: [][]byte{[]byte(string(runes[i]))}})
			continue
		}
		if i+1 >= len(runes) {
			return nil, fmt.Errorf("掩码以单独的 ? 结尾，字面问号请写成 ??")
		}
		i++
		token := runes[i]
		if token == '?' {
			slots = append(slots, slot{choices: [][]byte{[]byte("?")}})
			continue
		}
		choices, ok := tables[token]
		if !ok {
			return nil, fmt.Errorf("未知掩码 ?%c（可用 ?d ?l ?u ?h ?s ?a，字面问号写 ??）", token)
		}
		slots = append(slots, slot{choices: choices})
	}
	return slots, nil
}
