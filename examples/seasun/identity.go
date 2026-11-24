// Package seasun 展示 seasun 的 UID 命令如何使用 moemoe，业务规则不属于框架核心。
package seasun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"moemoe"
)

// Identity 回复 UID 身份信息，忽略参数，并按 seasun 的 common.report 处理发送失败提示。
// 原错误仍返回框架记录；主命令及别名的注册方式见 README.md。
func Identity(ctx context.Context, event *moemoe.GroupAtMessage, _ string) error {
	text := fmt.Sprintf("机器人：%s（%s）\n机器人 openid：%s\n群 openid：%s\n发言人 openid：%s",
		event.Bot.Name, event.Bot.ID, event.Bot.OpenID, event.Data.GroupOpenID, event.UserOpenID())
	_, err := event.SendText(ctx, text)
	if err == nil || ctx.Err() != nil {
		return err
	}

	message := "出了点问题，已经记下来了"
	var callErr *moemoe.CallError
	if errors.As(err, &callErr) {
		var body map[string]any
		if json.Unmarshal(callErr.Body, &body) == nil {
			code := body["err_code"]
			empty := code == nil || code == false || code == float64(0) || code == ""
			switch value := code.(type) {
			case []any:
				empty = len(value) == 0
			case map[string]any:
				empty = len(value) == 0
			}
			if empty {
				code = body["code"]
			}
			switch code.(type) {
			case []any, map[string]any:
				return errors.Join(err, errors.New("错误码不是标量，无法选择异常提示"))
			}
			switch code {
			case float64(40034141):
				message = "该图片内容无法发送，请联系管理员"
			case float64(40034006):
				message = "该消息内容无法发送，请联系管理员"
			case float64(40054002), float64(40034105):
				return err
			}
		}
	}
	if _, noticeErr := event.SendText(ctx, message); noticeErr != nil {
		return errors.Join(err, fmt.Errorf("发送异常提示: %w", noticeErr))
	}
	return err // 原失败交给框架回调边界记录一次。
}
