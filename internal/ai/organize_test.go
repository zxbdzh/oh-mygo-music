package ai

import "testing"

// 不能让模型用重复、缺漏或越界的编号操作预览外的歌。
func TestPlaylistPlanBoundaries(t *testing.T) {
	for _, item := range []struct {
		group, order string
		ok           bool
	}{{"1,2", "2,1", true}, {"1,1", "1,2", false}, {"1", "2,1", false}, {"1,2", "1,3", false}, {"0,2", "1,2", false}, {"1,2", "2,2", false}} {
		_, err := parsePlaylistPlan(`{"title":"a","description":"b","groups":[{"name":"c","reason":"d","songs":[`+item.group+`]}],"order":[`+item.order+`]}`, 2)
		if (err == nil) != item.ok {
			t.Fatalf("%+v: %v", item, err)
		}
	}
}
