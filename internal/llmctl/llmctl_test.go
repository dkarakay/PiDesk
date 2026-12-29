package llmctl

import (
	"testing"
	"time"
)

func TestFlow(t *testing.T) {
	dir := t.TempDir()
	c, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	if c.Authorized("") || c.Authorized("nope") || !c.Authorized(c.token) {
		t.Fatal("token check")
	}
	if again, _ := New(dir); again.token != c.token {
		t.Fatal("token not kept")
	}
	c.Request("start")
	if st := c.Status(); st.State != "waking" {
		t.Fatalf("before the helper: %+v", st)
	}
	if id, cmd := c.Next(Off); cmd != "start" || id == 0 {
		t.Fatalf("first poll: %d %q", id, cmd)
	}
	if _, cmd := c.Next(Starting); cmd != "" {
		t.Fatal("command handed out twice")
	}
	if st := c.Status(); st.State != Starting || !st.Helper {
		t.Fatalf("%+v", st)
	}
	c.Next(Ready)
	if st := c.Status(); st.State != Ready || st.Since != 0 {
		t.Fatalf("%+v", st)
	}
	c.Request("stop")
	if _, cmd := c.Next(Ready); cmd != "stop" {
		t.Fatal("stop not handed out")
	}
	if st := c.Status(); st.State != Stopping {
		t.Fatalf("%+v", st)
	}
	c.Next(Off)
	now = now.Add(time.Minute) // helper silent (PC asleep)
	if st := c.Status(); st.State != Off || st.Helper {
		t.Fatalf("%+v", st)
	}
	c.Request("start")
	now = now.Add(11 * time.Minute)
	if st := c.Status(); st.Error == "" || st.State != Off {
		t.Fatalf("give up: %+v", st)
	}
}
