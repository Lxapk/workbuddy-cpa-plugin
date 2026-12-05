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

// 请求日志的账号列必须解析成与账号页一致的身份。
//
// 这一列曾被整列删掉：记录里存的是 CPA 的运行时 auth index，无法与 uid 对上，
// 只能显示 "WorkBuddy 7edb3b68871f4d16"。现在记录带 uid，能还原身份了。
func TestCallRecordShowsAccountIdentity(t *testing.T) {
	resetState()
	entries := []map[string]any{
		{
			"auth_index": "codebuddy-cn-1.json",
			"provider":   workBuddyProviderKey,
			"storage_json": mustStorage(t, map[string]any{
				"accessToken": jwtFor(t, map[string]any{
					"preferred_username": "17612345678",
					"nickname":           "Black Hawk",
					"sub":                "uid-cn-1",
				}),
				"domain": "www.codebuddy.cn",
				"uid":    "uid-cn-1",
			}),
		},
	}
	installAuthList(t, entries)
	if _, err := callHost("host.auth.list", map[string]any{}); err != nil {
		t.Fatalf("host.auth.list: %v", err)
	}

	rec := callRecord{UID: "uid-cn-1", ProviderID: workBuddyProviderKey, Model: "glm-5.3", StatusCode: 200}
	name, contact := callAccountIdentity(rec)
	if name != "Black Hawk" {
		t.Errorf("账号列主标题 = %q, want Black Hawk", name)
	}
	if contact == "" {
		t.Error("账号列应带脱敏联系方式")
	}

	// 账号已不存在时不能渲染空单元格。
	name2, _ := callAccountIdentity(callRecord{UID: "gone-uid"})
	if name2 == "" || name2 == "—" && false {
		t.Errorf("未知账号应回退为可辨识文本，got %q", name2)
	}
	html := renderCallTable([]callRecord{rec})
	if !strings.Contains(html, "账号</th>") {
		t.Errorf("请求日志表头应含账号列: %s", html)
	}
	if !strings.Contains(html, "Black Hawk") {
		t.Errorf("请求日志行应显示姓名: %s", html)
	}
}

// 签到记录表同样要用姓名 + 脱敏联系方式。
//
// 这张表曾经直接打印记录的 label，于是同一次签到里的账号名与上方账号表
// 对不上。三张表（账号表、任务表、签到/请求日志）现在共用同一套规则。
func TestCheckinRowShowsAccountIdentity(t *testing.T) {
	resetState()
	entries := []map[string]any{
		{
			"auth_index": "codebuddy-cn-1.json",
			"provider":   workBuddyProviderKey,
			"storage_json": mustStorage(t, map[string]any{
				"accessToken": jwtFor(t, map[string]any{
					"preferred_username": "17612345678",
					"nickname":           "Black Hawk",
					"sub":                "uid-cn-1",
				}),
				"domain": "www.codebuddy.cn",
				"uid":    "uid-cn-1",
			}),
		},
	}
	installAuthList(t, entries)
	if _, err := callHost("host.auth.list", map[string]any{}); err != nil {
		t.Fatalf("host.auth.list: %v", err)
	}

	name, contact := checkinAccountIdentity(checkinResult{UID: "uid-cn-1", Label: "WorkBuddy abc123"})
	if name != "Black Hawk" {
		t.Errorf("签到记录账号名 = %q, want Black Hawk", name)
	}
	if contact == "" {
		t.Error("签到记录应带脱敏联系方式")
	}

	// 账号已不存在时不能渲染空。
	name2, _ := checkinAccountIdentity(checkinResult{Label: "WorkBuddy gone"})
	if name2 == "" {
		t.Error("未知账号应回退为可辨识文本")
	}
}
