package imsreset

import (
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestResetRunsOncePerAgentLifetime(t *testing.T) {
	calls := 0
	s := &Sink{reset: func(*maa.Tasker) error {
		calls++
		return nil
	}}

	s.OnTaskerTask(nil, maa.EventStatusStarting, maa.TaskerTaskDetail{TaskID: 1, Entry: "FirstTask"})
	s.OnTaskerTask(nil, maa.EventStatusStarting, maa.TaskerTaskDetail{TaskID: 2, Entry: "SecondTask"})
	s.OnTaskerTask(nil, maa.EventStatusSucceeded, maa.TaskerTaskDetail{TaskID: 2, Entry: "SecondTask"})
	s.OnTaskerTask(nil, maa.EventStatusFailed, maa.TaskerTaskDetail{TaskID: 3, Entry: "ThirdTask"})

	if calls != 1 {
		t.Fatalf("reset called %d times, want 1", calls)
	}
}

func TestPostStopMarkerDoesNotReset(t *testing.T) {
	calls := 0
	s := &Sink{reset: func(*maa.Tasker) error {
		calls++
		return nil
	}}

	s.OnTaskerTask(nil, maa.EventStatusStarting, maa.TaskerTaskDetail{TaskID: 1, Entry: postStopEntry})
	s.OnTaskerTask(nil, maa.EventStatusStarting, maa.TaskerTaskDetail{TaskID: 2, Entry: "RealTask"})

	if calls != 1 {
		t.Fatalf("reset called %d times, want 1", calls)
	}
}
