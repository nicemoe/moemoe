package moemoe_test

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/nicemoe/moemoe"
)

// 样本来自安装版 Python moemoe 0.0.8 的 Args 和 shlex 实际执行，源码哈希保存在样本中。
func TestArgsMatchPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/args.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Cases []struct {
			Name  string
			Input string
			Raw   string
			Parts []string
			Get   []struct {
				Index int
				Value *string
			}
			Rest []struct {
				Start int
				Value string
			}
			SyntaxError string `json:"syntax_error"`
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Cases) == 0 {
		t.Fatal("没有参数对照样本")
	}
	for _, tc := range reference.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			args, err := moemoe.ParseArgs(tc.Input)
			if tc.SyntaxError != "" {
				// 用户已确认：Go 版明确报错，不采用 Python Args 的静默回退。
				var want error
				switch tc.SyntaxError {
				case "No closing quotation":
					want = moemoe.ErrUnclosedQuote
				case "No escaped character":
					want = moemoe.ErrIncompleteEscape
				default:
					t.Fatalf("未核对的 Python 语法错误: %q", tc.SyntaxError)
				}
				if !errors.Is(err, want) || args.Raw != "" || args.Parts != nil {
					t.Fatalf("语法错误未明确返回或留下部分解析结果: args=%+v err=%v", args, err)
				}
				return
			}
			if err != nil || args.Raw != tc.Raw || !slices.Equal(args.Parts, tc.Parts) {
				t.Fatalf("参数与 Python 不符: args=%+v err=%v wantRaw=%q wantParts=%q", args, err, tc.Raw, tc.Parts)
			}
			for _, check := range tc.Get {
				value, ok := args.Get(check.Index)
				if check.Value == nil {
					if ok || value != "" {
						t.Fatalf("Get(%d) 越界仍返回参数: value=%q ok=%v", check.Index, value, ok)
					}
					continue
				}
				if !ok || value != *check.Value {
					t.Fatalf("Get(%d) 不符: value=%q ok=%v want=%q", check.Index, value, ok, *check.Value)
				}
			}
			for _, check := range tc.Rest {
				if got := args.Rest(check.Start); got != check.Value {
					t.Fatalf("Rest(%d)=%q，期望 %q", check.Start, got, check.Value)
				}
			}
		})
	}
}
