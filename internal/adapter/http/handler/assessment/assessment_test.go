package assessment

import (
	"encoding/json"
	"testing"
	"time"

	assessmentdomain "limen/internal/domain/assessment"
)

func TestScoreJSONIncludesKKMDecision(t *testing.T) {
	kkm := 75.0
	passed := true
	item := assessmentdomain.ScoreDetail{
		AssessmentScore: assessmentdomain.AssessmentScore{
			AssessmentID:  "assessment-1",
			StudentUserID: "student-1",
			Score:         75,
			UpdatedAt:     time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		StudentName: "Student One",
		KKM:         &kkm,
		Passed:      &passed,
	}
	body, err := json.Marshal(scoreJSON(item))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["kkm"] != 75.0 || got["passed"] != true {
		t.Fatalf("unexpected JSON: %s", body)
	}
}

func TestScoreJSONNullKKMDecision(t *testing.T) {
	body, err := json.Marshal(scoreJSON(assessmentdomain.ScoreDetail{}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["kkm"] != nil || got["passed"] != nil {
		t.Fatalf("expected null KKM and decision: %s", body)
	}
}
