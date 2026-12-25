package main

import (
	"testing"
	"time"
)

func TestDesktopReview(t *testing.T) {
	a := newApp(Settings{Demo: true, Workers: 2, Profile: "live", Endpoint: "https://invalid.example"})
	a.ctx = t.Context()
	defer a.shutdown()
	if a.Settings().Profile != "offline" || a.Settings().Endpoint != "" {
		t.Fatal("live settings in demo")
	}
	if _, err := a.Inspect("infra-state"); err == nil {
		t.Fatal("accepted unlisted bucket")
	}
	buckets, err := a.Buckets()
	if err != nil || len(buckets) == 0 {
		t.Fatal(err)
	}
	name := *buckets[0].Name
	if _, err = a.Inspect(name); err != nil {
		t.Fatal(err)
	}
	if a.Start("wrong", true) == nil || a.Start(name, false) == nil {
		t.Fatal("ignored confirmation")
	}
	if _, err = a.Inspect(*buckets[1].Name); err != nil || a.Start(name, true) == nil {
		t.Fatal("accepted stale review", err)
	}
	if err = a.Start(*buckets[1].Name, true); err != nil {
		t.Fatal(err)
	}
	if !a.busy() || a.Start(name, true) == nil {
		t.Fatal("allowed overlapping jobs")
	}
	if _, err = a.Buckets(); err == nil {
		t.Fatal("refreshed during deletion")
	}
	a.Stop()
	for end := time.Now().Add(3 * time.Second); a.busy() && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if !a.Status().Stopped || a.Start(*buckets[1].Name, true) == nil {
		t.Fatal("stop or review reset failed", a.Status())
	}
}

func TestStorageFollowsInspection(t *testing.T) {
	a := newApp(Settings{Demo: true, Workers: 1})
	a.ctx = t.Context()
	defer a.shutdown()
	if _, err := a.Buckets(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Inspect("infra-state"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Storage("atlas-edge-logs"); err == nil {
		t.Fatal("loaded a different bucket")
	}
	series, err := a.Storage("infra-state")
	if err != nil || len(series) != 30 || series[29].Value <= 248 {
		t.Fatal(series, err)
	}
	if _, err := a.Inspect("exports-sandbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Storage("infra-state"); err == nil {
		t.Fatal("loaded old bucket")
	}
}
