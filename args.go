package moemoe

import (
	"errors"
	"strings"
)

// ErrUnclosedQuote 表示参数中的单引号或双引号未闭合。
var ErrUnclosedQuote = errors.New("参数引号未闭合")

// ErrIncompleteEscape 表示参数末尾的反斜杠缺少待转义字符。
var ErrIncompleteEscape = errors.New("参数末尾缺少转义字符")

// Args 保存参数原文和拆分结果，由 ParseArgs 创建。
// Raw 去除首尾空白，保留内部引号、转义和空白；Parts 按顺序保存解析后的参数。
type Args struct {
	Raw   string
	Parts []string
}

// ParseArgs 按 Python moemoe 0.0.8 所用 shlex.split 的引号与转义规则拆分参数。
// 参数以空格、制表符、回车或换行分隔；相邻的带引号和未带引号文本合为一个参数。
// 单引号内原样保留；双引号内只移除双引号或反斜杠之前的转义反斜杠。
// 未闭合引号或不完整转义返回错误和零值 Args，不沿用 Python 版的空白拆分回退。
func ParseArgs(raw string) (Args, error) {
	args := Args{Raw: strings.TrimFunc(raw, isCommandSpace)}
	var part strings.Builder
	var quote byte
	started := false
	for i := 0; i < len(args.Raw); i++ {
		char := args.Raw[i]
		if quote == '\'' {
			if char == '\'' {
				quote = 0
			} else {
				part.WriteByte(char)
			}
			continue
		}
		if char == '\\' {
			if i+1 == len(args.Raw) {
				return Args{}, ErrIncompleteEscape
			}
			i++
			next := args.Raw[i]
			if quote == '"' && next != '"' && next != '\\' {
				part.WriteByte('\\')
			}
			part.WriteByte(next)
			started = true
			continue
		}
		if quote == '"' {
			if char == '"' {
				quote = 0
			} else {
				part.WriteByte(char)
			}
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
			started = true
		case ' ', '\t', '\r', '\n':
			if started {
				args.Parts = append(args.Parts, part.String())
				part.Reset()
				started = false
			}
		default:
			part.WriteByte(char)
			started = true
		}
	}
	if quote != 0 {
		return Args{}, ErrUnclosedQuote
	}
	if started {
		args.Parts = append(args.Parts, part.String())
	}
	return args, nil
}

// Get 读取从零开始的参数；负下标或越界返回 false，空引号解析出的空字符串返回 true。
func (a Args) Get(index int) (string, bool) {
	if index < 0 || index >= len(a.Parts) {
		return "", false
	}
	return a.Parts[index], true
}

// Rest 在 start <= 0 时返回 Raw；正数时将该下标起的 Parts 用一个空格连接。
// 正数起点不会保留参数之间原有的空白或引号；越界返回空字符串。
func (a Args) Rest(start int) string {
	if start <= 0 {
		return a.Raw
	}
	if start >= len(a.Parts) {
		return ""
	}
	return strings.Join(a.Parts[start:], " ")
}
