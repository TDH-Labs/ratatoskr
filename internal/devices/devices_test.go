package devices

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tmpBook(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "commander-devices.json")
}

func TestIsYggAddress(t *testing.T) {
	cases := map[string]bool{
		"200::1":             true,
		"0201:abcd::2":       true,
		"300::1":             true, // 0x03 is still inside 0200::/7
		"0200::dead:beef":    true,
		"fe80::1":            false, // link-local
		"::1":                false, // loopback
		"2001:db8::1":        false, // global unicast
		"192.168.1.1":        false, // IPv4
		"not-an-address":     false,
		"::ffff:192.168.1.1": false, // IPv4-mapped
	}
	for addr, want := range cases {
		if got := IsYggAddress(addr); got != want {
			t.Errorf("IsYggAddress(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestNormalizeAddress(t *testing.T) {
	if got := NormalizeAddress("0200:0000:0000:0000:0000:0000:0000:0001"); got != "200::1" {
		t.Errorf("normalize = %q, want 200::1", got)
	}
	if got := NormalizeAddress("garbage"); got != "" {
		t.Errorf("invalid normalize = %q, want empty", got)
	}
}

func TestAddValidationAndDuplicates(t *testing.T) {
	path := tmpBook(t)
	if _, err := AddDevice(path, "", "200::1", ""); err == nil {
		t.Error("empty name should fail")
	}
	if _, err := AddDevice(path, "bad/name", "200::1", ""); err == nil {
		t.Error("invalid name chars should fail")
	}
	if _, err := AddDevice(path, "Laptop", "fe80::1", ""); err == nil {
		t.Error("non-ygg address should fail")
	}
	if _, err := AddDevice(path, "Laptop", "200::1", "home"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddDevice(path, "Other", "0200::1", ""); err == nil {
		t.Error("duplicate address (normalized) should fail")
	}
	if _, err := AddDevice(path, "laptop", "200::2", ""); err == nil {
		t.Error("duplicate name (case-insensitive) should fail")
	}
}

func TestUpdateRemoveRoundTrip(t *testing.T) {
	path := tmpBook(t)
	if _, err := AddDevice(path, "Laptop", "200::1", "x"); err != nil {
		t.Fatal(err)
	}
	newName := "Workstation"
	rec, err := UpdateDevice(path, "0200::1", &newName, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec["name"] != "Workstation" {
		t.Errorf("rename failed: %v", rec)
	}
	removed, err := RemoveDevice(path, "200::1")
	if err != nil || !removed {
		t.Fatalf("remove = %v, %v", removed, err)
	}
	if again, _ := RemoveDevice(path, "200::1"); again {
		t.Error("removing an absent device should report false")
	}
}

func TestHostsExport(t *testing.T) {
	path := tmpBook(t)
	if _, err := AddDevice(path, "My Laptop", "200::1", ""); err != nil {
		t.Fatal(err)
	}
	out := HostsExport(path, "")
	want := "200::1\tmy-laptop my-laptop.ygg"
	if !strings.Contains(out, want) {
		t.Errorf("hosts export missing %q:\n%s", want, out)
	}
	if !strings.Contains(out, "# Ratatoskr device book") {
		t.Error("hosts export missing header")
	}
}

func TestListNoCheckOnlineDefaults(t *testing.T) {
	path := tmpBook(t)
	AddDevice(path, "A", "200::1", "")
	list := ListDevices(path, false)
	if len(list) != 1 {
		t.Fatalf("want 1 device, got %d", len(list))
	}
	if v, ok := list[0]["online"]; !ok || v != nil {
		t.Errorf("online default = %v, want nil", v)
	}
}

func TestParallelReachability(t *testing.T) {
	path := tmpBook(t)
	addrs := []string{"200::1", "200::2", "200::3", "200::4", "200::5", "200::6", "200::7", "200::8"}
	for i, a := range addrs {
		if _, err := AddDevice(path, "dev"+string(rune('A'+i)), a, ""); err != nil {
			t.Fatal(err)
		}
	}

	var inFlight, maxConcurrent int32
	orig := probe
	t.Cleanup(func() { probe = orig })
	probe = func(address string) (bool, *float64) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			m := atomic.LoadInt32(&maxConcurrent)
			if cur <= m || atomic.CompareAndSwapInt32(&maxConcurrent, m, cur) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		lat := float64(1)
		return true, &lat
	}

	list := ListDevices(path, true)
	if len(list) != len(addrs) {
		t.Fatalf("want %d devices, got %d", len(addrs), len(list))
	}
	// Order preserved + every device annotated online.
	for i, a := range addrs {
		if list[i]["address"] != a {
			t.Errorf("order not preserved at %d: %v != %v", i, list[i]["address"], a)
		}
		if list[i]["online"] != true {
			t.Errorf("device %d not annotated online", i)
		}
	}
	if atomic.LoadInt32(&maxConcurrent) < 2 {
		t.Errorf("probes did not run in parallel (max concurrency = %d)", maxConcurrent)
	}
}
