package itemtransfer

import (
	"image"
	"testing"
)

func TestMatchContainerTooltip(t *testing.T) {
	cases := []struct {
		name, target string
		texts        []string
		want         bool
	}{
		{"red copper solution", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "材料", "。已盛装赤铜溶液"}, true},
		{"adjacent wrong liquid", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "材料", "○ 已盛装锦草溶液"}, false},
		{"unreadable contents", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "材料", "已盛装"}, false},
		{"empty bottle", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "材料"}, false},
		{"wrong container", "紫晶质瓶(赤铜溶液)", []string{"高晶质瓶", "已盛装赤铜溶液"}, false},
		{"wrong suffix", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "已盛装赤铜溶液其他"}, false},
		{"ambiguous contents", "紫晶质瓶(赤铜溶液)", []string{"紫晶质瓶", "已盛装赤铜溶液", "已盛装锦草溶液"}, false},
		{"filled gas jar", "赤铜耐压罐(气态赫铜)", []string{"赤铜耐压罐", "材料", "。已盛装气态赫铜"}, true},
		{"wrong gas", "赤铜耐压罐(气态赫铜)", []string{"赤铜耐压罐", "已盛装气态赤铜"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bottle, contents, ok := splitFilledContainerName(tc.target)
			if !ok {
				t.Fatalf("could not split %q", tc.target)
			}
			if got := matchContainerTooltip(tc.texts, bottle, contents); got != tc.want {
				t.Errorf("matching %v against %q = %t, want %t", tc.texts, tc.target, got, tc.want)
			}
		})
	}
}

func TestShouldVerifyContainerTooltip(t *testing.T) {
	cases := []struct {
		itemID, controller, language string
		want                         bool
	}{
		{"item_fbottle_glass_copper", "Win32-Front", "zh_cn", true},
		{"item_gasjar_copper_gas_copper_enr", "Win32-Front", "zh_cn", true},
		{"item_crystal_enr_powder", "Win32-Front", "zh_cn", false},
		{"item_fbottle_glass_copper", "CloudWeb", "zh_cn", false},
		{"item_fbottle_glass_copper", "Win32-Front", "en_us", false},
	}
	for _, tc := range cases {
		if got := shouldVerifyContainerTooltip([]string{tc.itemID}, tc.controller, tc.language); got != tc.want {
			t.Errorf("tooltip selection for %s / %s / %s = %t, want %t", tc.itemID, tc.controller, tc.language, got, tc.want)
		}
	}
}

func TestContainerTooltipROI(t *testing.T) {
	bounds := image.Rect(0, 0, 1280, 720)
	roi := containerTooltipROI(537, 337, bounds)
	box := image.Rect(roi.X(), roi.Y(), roi.X()+roi.Width(), roi.Y()+roi.Height())
	// The bottom line is below the bottle name and material type in the reported screenshot.
	if !image.Rect(566, 353, 675, 406).In(box) {
		t.Errorf("ROI %v does not contain both tooltip lines", box)
	}
	roi = containerTooltipROI(1080, 441, bounds)
	box = image.Rect(roi.X(), roi.Y(), roi.X()+roi.Width(), roi.Y()+roi.Height())
	if !box.In(bounds) || box.Min.X >= 1080-155 {
		t.Errorf("rightmost backpack slot ROI %v must allow a tooltip to the left", box)
	}
}
