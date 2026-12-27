package ai

import (
	"slices"
	"testing"
)

// 模型只能排序现有候选；不合适时可以明确返回空列表，不能借越界或重复编号插歌。
func TestDJOrder(t *testing.T) {
	for _, answer := range []string{`{}`, `{"order":[0]}`, `{"order":[2,2]}`, `{"order":[3]}`, `{"order":["1"]}`} {
		if _, err := djOrder(answer, 2); err == nil {
			t.Errorf("accepted %s", answer)
		}
	}
	if got, err := djOrder(`{"order":[2,1]}`, 2); err != nil || !slices.Equal(got, []int{1, 0}) {
		t.Fatalf("order: %v, %v", got, err)
	}
	if got, err := djOrder(`{"order":[]}`, 2); err != nil || len(got) != 0 {
		t.Fatal("empty result must not select a fallback")
	}
}
