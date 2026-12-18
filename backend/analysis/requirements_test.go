package analysis

import (
	"reflect"
	"testing"
)

func TestRequirements(t *testing.T) {
	cases := []struct {
		job  string
		want []Requirement
	}{
		{"Go to search\nWhat You’ll Do\nBuild APIs\nMinimum of 40 hours per week\nPreferred Qualifications:\nSwift\nBenefits\nHealth accounts", []Requirement{{"Build APIs", 3}, {"Swift", 1}}},
		{"React and Go", []Requirement{{"React and Go", 0}}},
		{"Required: Python\nPreferred: Redis", []Requirement{{"Required: Python", 3}, {"Preferred: Redis", 1}}},
		{"Benefits\nTravel\nRequirements\nSQL", []Requirement{{"SQL", 3}}},
	}
	for _, tc := range cases {
		if got := Requirements(tc.job); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %#v, want %#v", tc.job, got, tc.want)
		}
	}
}
