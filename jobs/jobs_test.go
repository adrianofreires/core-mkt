package jobs

import (
	"slices"
	"testing"
)

func TestTheWorkerTakesEveryQueueByDefault(t *testing.T) {
	for _, test := range []struct{ got, want []string }{
		{[]string{"erp", "queue:work", "--concurrency=2"}, []string{"erp", "queue:work", "--concurrency=2", "--queue=critical-auth,default"}},
		{[]string{"erp", "queue:work", "--queue=default"}, nil},
		{[]string{"erp", "queue:work", "-queue", "default"}, nil},
		{[]string{"erp", "serve"}, nil},
		{[]string{"erp"}, nil},
	} {
		want := test.want
		if want == nil {
			want = test.got
		}
		if got := WorkEveryQueue(test.got); !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}
