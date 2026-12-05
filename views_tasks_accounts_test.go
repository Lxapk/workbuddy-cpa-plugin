package main

import (
	"strings"
	"testing"
)

// 任务页与账号页必须用同一套身份展示：姓名做主标题，脱敏联系方式做副标题。
//
// 两处曾各写一套：账号页显示姓名，任务页退回 uid，同一个账号在两个标签页里
// 长得完全不一样。
func TestTaskRowUsesAccountIdentity(t *testing.T) {
	row := taskRow{
		Label:       "WorkBuddy cb56d65f-9921-40f0-885b-b718934ce69e",
		UID:         "cb56d65f-9921-40f0-885b-b718934ce69e",
		Variant:     "cn",
		DisplayName: "Black Hawk",
		Contact:     "176******56",
	}
	html := renderTaskAccountRow(row)

	if !strings.Contains(html, "Black Hawk") {
		t.Errorf("任务页主标题应为姓名，实际: %s", html)
	}
	if !strings.Contains(html, "176******56") {
		t.Errorf("任务页副标题应为脱敏联系方式，实际: %s", html)
	}
	// 主标题位置上不应再出现纯 uid。
	if strings.Contains(html, "<strong>WorkBuddy cb56d65f") {
		t.Errorf("主标题仍是 uid 形态: %s", html)
	}
}

// 没有身份信息时退回 uid，不能渲染成空标题。
func TestTaskRowFallsBackToIdentifier(t *testing.T) {
	row := taskRow{
		Label: "cb56d65f-9921-40f0-885b-b718934ce69e",
		UID:   "cb56d65f-9921-40f0-885b-b718934ce69e",
	}
	html := renderTaskAccountRow(row)
	if !strings.Contains(html, "cb56d65f") {
		t.Errorf("缺少身份时应显示标识，实际: %s", html)
	}
	// 与账号页共用 acct-name 结构，保证样式一致。
	if !strings.Contains(html, `class="acct-name"`) {
		t.Errorf("任务页应复用账号页的 acct-name 结构: %s", html)
	}
}
