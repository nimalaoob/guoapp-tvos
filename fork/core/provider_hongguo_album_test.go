package core

import (
	"encoding/json"
	"testing"
)

// 真实站源数据（2026-12-15 实测，红果）：
//   《空间囤货！末世求生》系列五季共享 related_album_id = 7699702143464262680，
//   但剧名分成三种 base，靠剧名永远拼不成一个系列：
//     第 1 季 空间囤货！我有四合院末世求生           （无季后缀）
//     第 2 季 空间囤货！末世求生我有四合院第二季
//     第 3 季 空间囤货！末世求生我有四合院第三季
//     第 4 季 空间囤货！末世求生我有四合院第四季
//     第 5 季 空间囤货！末世求生第五季
//
//   《聚宝盆》是单部剧，没有 related_album_id；
//   《聚宝仙盆之杂灵根才是真BOSS》全家是另一个 album（7619198149772446782）。
//   这些断言就是按上面的真实值写的，改代码时不要放宽。

func TestHongguoAlbumIDFromDetail(t *testing.T) {
	// 详情接口：related_album_id 是数字或字符串都要认。
	got := hongguoAlbumID(map[string]any{"related_album_id": mustNumber("7699702143464262680")})
	if got != "7699702143464262680" {
		t.Fatalf("album from number = %q", got)
	}
	got = hongguoAlbumID(map[string]any{"related_album_id": "7699702143464262680"})
	if got != "7699702143464262680" {
		t.Fatalf("album from string = %q", got)
	}
}

// 单部剧没有 album：必须回空，不能拿别的字段凑一个。
func TestHongguoAlbumIDAbsentStaysEmpty(t *testing.T) {
	if got := hongguoAlbumID(map[string]any{"series_id": "123"}); got != "" {
		t.Fatalf("expected empty album, got %q", got)
	}
	// 非数字的脏值也回空（不能当成合法 album 键）。
	if got := hongguoAlbumID(map[string]any{"related_album_id": "abc"}); got != "" {
		t.Fatalf("expected empty album for junk, got %q", got)
	}
}

// 「同系列」和「同作品改编」都带 album_id，但只有前者是同一部剧的各季。
// 混用会把漫剧/真人版的改编作品并进同一个系列——这是必须区分的一条。
func TestHongguoSeriesAlbumIgnoresAdaptation(t *testing.T) {
	row := map[string]any{
		"cell_long_press_action": map[string]any{
			"new_long_press_action_card_playlet": []any{
				map[string]any{
					"selection_head": "同作品改编",
					"selection_dislike_report_extra": map[string]any{"ip_id": "7705740347556514878"},
				},
				map[string]any{
					"selection_head": "同系列",
					"selection_dislike_report_extra": map[string]any{"album_id": "7699702143464262680"},
				},
			},
		},
	}
	if got := hongguoSeriesAlbumFromCell(row); got != "7699702143464262680" {
		t.Fatalf("series album = %q", got)
	}
	// 只有「同作品改编」时必须是空——不能把 IP 关联当成系列。
	adaptationOnly := map[string]any{
		"cell_long_press_action": map[string]any{
			"new_long_press_action_card_playlet": []any{
				map[string]any{
					"selection_head": "同作品改编",
					"selection_dislike_report_extra": map[string]any{"ip_id": "7705740347556514878"},
				},
			},
		},
	}
	if got := hongguoSeriesAlbumFromCell(adaptationOnly); got != "" {
		t.Fatalf("adaptation-only should give empty album, got %q", got)
	}
}

// 归组键：空 album 必须回空（调用方据此退回剧名判据），
// 不同站源即使 album 恰好相同也不能混。
func TestHongguoAlbumKey(t *testing.T) {
	if got := hongguoAlbumKey("hongguo", ""); got != "" {
		t.Fatalf("empty album should give empty key, got %q", got)
	}
	if got := hongguoAlbumKey("hongguo", "1"); got != "hongguo|album:1" {
		t.Fatalf("key = %q", got)
	}
	if hongguoAlbumKey("hongguo", "1") == hongguoAlbumKey("hema", "1") {
		t.Fatal("different sources must not share an album key")
	}
}

// 补 album 前的「是否像多季」判据用的是核心的季号解析：
// 带「第N季」和「N季」都算，没有后缀不算（第 1 季靠剧名一致去认）。
func TestHongguoSeasonDetection(t *testing.T) {
	cases := map[string]int{
		"空间囤货！末世求生第五季":         5,
		"空间囤货！末世求生我有四合院第二季":     2,
		"聚宝仙盆之杂灵根才是真BOSS第十八季":   18,
		"空间囤货！我有四合院末世求生":        0,
		"聚宝盆":                   0,
	}
	for title, want := range cases {
		_, got, _, _ := hongguoSearchSeason(title)
		if got != want {
			t.Errorf("season(%q) = %d, want %d", title, got, want)
		}
	}
}

// mustNumber 造一个和 json.Number 等价的数字值（详情接口用 UseNumber 解析）。
func mustNumber(s string) any {
	return json.Number(s)
}
