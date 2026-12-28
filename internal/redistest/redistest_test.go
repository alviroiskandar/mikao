package redistest

import "testing"

func TestSwitch(t *testing.T) {
	s := NewSwitch(t)
	client := At(t, s.URL())
	for range 2 {
		if err := client.Ping(t.Context()).Err(); err != nil {
			t.Fatal(err)
		}
		s.Off()
		if client.Ping(t.Context()).Err() == nil {
			t.Fatal("Redis answers while the switch is off")
		}
		s.On()
	}
}
