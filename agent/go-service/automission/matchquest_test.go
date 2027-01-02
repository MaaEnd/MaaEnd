package automission

import (
	"slices"
	"testing"
)

// 以下任务名、步骤名均取自 missions.json.gz 中的真实数据。

func newTitle(missionID string, variants ...string) textEntry {
	return textEntry{missionID: missionID, variants: variants}
}

func newQuests(descriptions ...string) *missionQuests {
	quests := &missionQuests{}
	for _, d := range descriptions {
		quests.objectives = append(quests.objectives, objectiveEntry{QuestID: d, DescIndex: -1, variants: []string{d}})
	}
	return quests
}

// setCurrentMission 设置正在做的任务，测试结束后还原。
func setCurrentMission(t *testing.T, taskID int64, missionID, title string) {
	t.Helper()
	saved := currentMission
	t.Cleanup(func() { currentMission = saved })
	currentMission.taskID = taskID
	currentMission.missionID = missionID
	currentMission.title = title
}

func TestLookupByPrefix(t *testing.T) {
	titles := []textEntry{
		newTitle("a1m7", "童心速绘·寻旅", "童心速繪·尋旅"),
		newTitle("a1m3", "童心速绘", "童心速繪"),
		newTitle("e7m1d5", "意外来袭", "意外來襲"),
		newTitle("e7m1", "意外来袭", "意外來襲"),
		newTitle("c6m1", "离群之狼", "離群之狼"),
	}
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"单匹配", "离群之狼", []string{"c6m1"}},
		{"完全一致的优先于更长的标题", "童心速绘", []string{"a1m3"}},
		{"更长的标题漏掉中点", "童心速绘寻旅", []string{"a1m7"}},
		{"繁体同名任务全部返回", "意外來襲", []string{"e7m1", "e7m1d5"}},
		{"标题被截断且没有完全一致的", "童心速", []string{"a1m3", "a1m7"}},
		{"没找到", "不存在的任务", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lookupByPrefix(c.text, titles); !slices.Equal(got, c.want) {
				t.Fatalf("lookupByPrefix(%q) = %v，期望 %v", c.text, got, c.want)
			}
		})
	}
}

func TestMatchMissions(t *testing.T) {
	quests := map[string]*missionQuests{
		"c6m1":    newQuests("与狼卫交谈", "通过扫描，追踪狼卫的痕迹", "通过扫描，进一步追踪狼卫的痕迹", "击败裂地者"),
		"c6m2":    newQuests("寻找叛徒留下的线索", "通过扫描，进一步追踪狼卫的痕迹", "击败裂地者", "跟随乔万尼"),
		"c33m1":   newQuests("检查访客登记表", "寻找货物运输委托单", "与看护人交谈"),
		"c33m1d5": newQuests("检查运输车", "寻找运输车的踪迹", "击败敌人"),
		"db01m1":  newQuests("撤离谷地像差", "升级辅助探测技术"),
		"db01m3":  newQuests("初入谷地像差", "继续前进", "击败敌人"),
	}
	cases := []struct {
		name        string
		description string
		missionIDs  []string
		want        []string
	}{
		{"支线唯一命中", "寻找叛徒留下的线索", []string{"c6m1", "c6m2"}, []string{"c6m2"}},
		{"步骤名称被截断仍唯一命中", "寻找叛徒留下", []string{"c6m1", "c6m2"}, []string{"c6m2"}},
		{"只对上第一个字的任务不算命中", "检查运输车", []string{"c33m1", "c33m1d5"}, []string{"c33m1d5"}},
		{"混合重要度命中支线", "升级辅助探测技术", []string{"db01m1", "db01m3"}, []string{"db01m1"}},
		{"混合重要度命中主线", "继续前进", []string{"db01m1", "db01m3"}, []string{"db01m3"}},
		{"步骤名称也相同时仍有多个", "击败裂地者", []string{"c6m1", "c6m2"}, []string{"c6m1", "c6m2"}},
		{"误读时不认错任务", "寻找口输车的踪迹", []string{"c33m1", "c33m1d5"}, nil},
		{"没有数据的任务不命中", "击败裂地者", []string{"unknown"}, nil},
		{"只有一个任务时保持原有的误读容忍", "寻找口输车的踪迹", []string{"c33m1d5"}, []string{"c33m1d5"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			matches := matchMissions(c.description, c.missionIDs, quests)
			if got := missionIDsOf(matches); !slices.Equal(got, c.want) {
				t.Fatalf("matchMissions(%q) = %v，期望 %v", c.description, got, c.want)
			}
			for _, match := range matches {
				if len(match.hits) == 0 {
					t.Fatalf("%s 命中但没有带回子步骤", match.missionID)
				}
			}
		})
	}
}

func TestAllCritical(t *testing.T) {
	importance := map[string]int{"e7m1": 0, "e7m1d5": 0, "db01m1": 1, "db01m3": 0}
	cases := []struct {
		name       string
		missionIDs []string
		want       bool
	}{
		{"单个主线", []string{"e7m1"}, true},
		{"同名任务全是主线", []string{"e7m1", "e7m1d5"}, true},
		{"同名任务里有支线", []string{"db01m1", "db01m3"}, false},
		{"重要度未知的不算主线", []string{"e7m1", "unknown"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := allCritical(c.missionIDs, importance); got != c.want {
				t.Fatalf("allCritical(%v) = %v，期望 %v", c.missionIDs, got, c.want)
			}
		})
	}
}

func TestMissionChanged(t *testing.T) {
	setCurrentMission(t, 1, "c6m1", "离群之狼")
	cases := []struct {
		name       string
		missionIDs []string
		title      string
		want       bool
	}{
		{"还是同一个任务", []string{"c6m1"}, "离群之狼", false},
		{"换成另一个任务", []string{"c33m1"}, "血色的叩问", true},
		{"同名任务里包含当前任务", []string{"c6m1", "c6m2"}, "离群之狼", false},
		{"换成别的同名任务", []string{"e7m1", "e7m1d5"}, "意外来袭", true},
		{"查不到且标题变了", nil, "未收录的任务", true},
		{"查不到但标题没变", nil, "离群·之狼", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := missionChanged(c.missionIDs, c.title); got != c.want {
				t.Fatalf("missionChanged(%v, %q) = %v，期望 %v", c.missionIDs, c.title, got, c.want)
			}
		})
	}
}

func TestPreferMission(t *testing.T) {
	matches := []missionMatch{{missionID: "c6m1"}, {missionID: "c6m2"}}

	if got := missionIDsOf(preferMission(matches, "c6m2")); !slices.Equal(got, []string{"c6m2"}) {
		t.Fatalf("命中里有当前任务时应只留它，得到 %v", got)
	}
	if got := missionIDsOf(preferMission(matches, "c6m3")); !slices.Equal(got, []string{"c6m1", "c6m2"}) {
		t.Fatalf("命中里没有当前任务时应原样返回，得到 %v", got)
	}
}

func TestRememberMission(t *testing.T) {
	setCurrentMission(t, 1, "c6m1", "离群之狼")

	rememberMission(1, "c6m1", "离群·之狼")
	if currentMission.title != "离群之狼" {
		t.Fatalf("同一个任务不应改动标题，得到 %q", currentMission.title)
	}
	rememberMission(1, "c6m2", "离群之狼")
	if currentMission.missionID != "c6m2" {
		t.Fatalf("同名任务接续时应改记新任务，得到 %q", currentMission.missionID)
	}
	rememberMission(2, "c33m1", "血色的叩问")
	if currentMission.taskID != 2 || currentMission.missionID != "c33m1" || currentMission.title != "血色的叩问" {
		t.Fatalf("新的任务运行应重新记录，得到 %+v", currentMission)
	}
}
