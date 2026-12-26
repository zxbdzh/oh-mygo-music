package ai

import "testing"

// 多选也只能接受本轮候选，重复或越权的 ID 不能占用三个名额。
func TestSmartChoicesBounded(t *testing.T) {
	lists := []Candidate{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	got, err := parseSuggestion(`{"choices":[{"playlist_id":"bad"},{"playlist_id":"a","confidence":2},{"playlist_id":"a"},{"playlist_id":"b"},{"playlist_id":"c"},{"playlist_id":"d"}],"new_name":"ignored"}`, lists, true)
	if err != nil || got.PlaylistID != "a" || got.Confidence != 1 || got.NewName != "" ||
		len(got.Alternatives) != 2 || got.Alternatives[0].PlaylistID != "b" || got.Alternatives[1].PlaylistID != "c" {
		t.Fatalf("choices = %+v, %v", got, err)
	}
	fallback, err := parseSuggestion(`{"choices":[],"new_name":" Night\nWalk "}`, lists, true)
	if err != nil || fallback.PlaylistID != "" || fallback.NewName != "Night Walk" {
		t.Fatalf("fallback = %+v, %v", fallback, err)
	}
}
