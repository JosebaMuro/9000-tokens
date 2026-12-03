package main

import (
	"reflect"
	"testing"
)

func TestKeylessToEnable(t *testing.T) {
	ps := []freeProvider{
		{Platform: "ovh", Keyless: true},
		{Platform: "kilo", Keyless: true, Configured: true},
		{Platform: "groq"},
		{Platform: "aihorde", Keyless: true},
		{Platform: "tanod", Keyless: true},
	}
	got := keylessToEnable(ps, []string{"tanod"})
	want := []string{"aihorde", "ovh"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
