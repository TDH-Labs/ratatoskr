// Package devices is Ratatoskr's per-node device book: friendly names mapped to
// Yggdrasil addresses (the sovereign analogue of Tailscale MagicDNS, with no
// central account). Online status comes from pinging each address over the mesh
// (ICMPv6). It reimplements the device book from the original Python backend.
package devices

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// YggCIDR is the Yggdrasil node address range.
const YggCIDR = "0200::/7"

// bookMu serializes the load-modify-save in AddDevice/UpdateDevice/RemoveDevice.
// Each reads the whole book, mutates a copy and writes it back, so two
// concurrent admin requests would otherwise both read the same pre-mutation
// list and the later save would drop the earlier one's device. The atomic
// rename in save() prevents a torn file, not a lost update. (Uniqueness checks
// on name/address are inside the critical section too, so two adds racing the
// same name can't both pass.)
var bookMu sync.Mutex

var (
	yggNet      *net.IPNet
	nameRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,62}$`)
	probe       = pingICMPv6 // injectable for tests
	maxParallel = 16
)

func init() {
	_, yggNet, _ = net.ParseCIDR(YggCIDR)
}

// DeviceError is a user-facing device-book error (returned verbatim in HTTP).
type DeviceError struct{ Msg string }

func (e *DeviceError) Error() string { return e.Msg }

// IsYggAddress reports whether addr is a valid Yggdrasil node address (0200::/7).
func IsYggAddress(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() != nil || ip.To16() == nil {
		return false
	}
	return yggNet.Contains(ip)
}

// NormalizeAddress returns the canonical (compressed) IPv6 form, or "" if addr
// is not a valid IPv6 address.
func NormalizeAddress(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To16() == nil || ip.To4() != nil {
		return ""
	}
	return ip.String()
}

func load(path string) []map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return []map[string]any{}
	}
	var doc struct {
		Devices []map[string]any `json:"devices"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return []map[string]any{}
	}
	if doc.Devices == nil {
		return []map[string]any{}
	}
	return doc.Devices
}

func save(path string, devices []map[string]any) error {
	data, err := json.MarshalIndent(map[string]any{"devices": devices}, "", "  ")
	if err != nil {
		return &DeviceError{"Could not write device book: " + err.Error()}
	}
	// A unique temp name (not a predictable "path.tmp") so a pre-planted
	// symlink can't redirect the write; os.CreateTemp's 0600 also fixes this
	// file's previous world-readable 0644.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return &DeviceError{"Could not write device book: " + err.Error()}
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil {
		os.Remove(name)
		return &DeviceError{"Could not write device book: " + werr.Error()}
	}
	if cerr != nil {
		os.Remove(name)
		return &DeviceError{"Could not write device book: " + cerr.Error()}
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return &DeviceError{"Could not write device book: " + err.Error()}
	}
	return nil
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05-07:00")
}

func dstr(d map[string]any, k string) string {
	s, _ := d[k].(string)
	return s
}

// AddDevice adds a device, failing on an invalid name/address or a duplicate.
func AddDevice(path, name, address, notes string) (map[string]any, error) {
	bookMu.Lock()
	defer bookMu.Unlock()

	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return nil, &DeviceError{"Name must be 1-63 chars: letters, digits, space, . _ -"}
	}
	if !IsYggAddress(address) {
		return nil, &DeviceError{"Address must be a valid Yggdrasil address (0200::/7)"}
	}
	address = NormalizeAddress(address)

	devices := load(path)
	for _, d := range devices {
		if dstr(d, "address") == address {
			return nil, &DeviceError{"A device with that address already exists"}
		}
		if strings.EqualFold(dstr(d, "name"), name) {
			return nil, &DeviceError{"A device with that name already exists"}
		}
	}
	record := map[string]any{
		"name":    name,
		"address": address,
		"notes":   strings.TrimSpace(notes),
		"added":   nowISO(),
	}
	devices = append(devices, record)
	if err := save(path, devices); err != nil {
		return nil, err
	}
	return record, nil
}

// UpdateDevice renames / re-notes an existing device (nil leaves a field as-is).
func UpdateDevice(path, address string, name, notes *string) (map[string]any, error) {
	bookMu.Lock()
	defer bookMu.Unlock()

	address = NormalizeAddress(address)
	devices := load(path)
	var target map[string]any
	for _, d := range devices {
		if dstr(d, "address") == address {
			target = d
			break
		}
	}
	if target == nil {
		return nil, &DeviceError{"Device not found"}
	}
	if name != nil {
		n := strings.TrimSpace(*name)
		if !nameRe.MatchString(n) {
			return nil, &DeviceError{"Name must be 1-63 chars: letters, digits, space, . _ -"}
		}
		for _, d := range devices {
			if dstr(d, "address") != address && strings.EqualFold(dstr(d, "name"), n) {
				return nil, &DeviceError{"A device with that name already exists"}
			}
		}
		target["name"] = n
	}
	if notes != nil {
		target["notes"] = strings.TrimSpace(*notes)
	}
	if err := save(path, devices); err != nil {
		return nil, err
	}
	return target, nil
}

// RemoveDevice removes a device by address, reporting whether one was removed.
func RemoveDevice(path, address string) (bool, error) {
	bookMu.Lock()
	defer bookMu.Unlock()

	address = NormalizeAddress(address)
	devices := load(path)
	remaining := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		if dstr(d, "address") != address {
			remaining = append(remaining, d)
		}
	}
	if len(remaining) == len(devices) {
		return false, nil
	}
	if err := save(path, remaining); err != nil {
		return false, err
	}
	return true, nil
}

// ListDevices returns all devices, optionally annotated with live reachability.
// Probes run in parallel (bounded), preserving input order.
func ListDevices(path string, checkOnline bool) []map[string]any {
	devices := load(path)
	if !checkOnline || len(devices) == 0 {
		for _, d := range devices {
			setDefault(d, "online", nil)
			setDefault(d, "latency_ms", nil)
		}
		return devices
	}

	results := make([]map[string]any, len(devices))
	sem := make(chan struct{}, min(maxParallel, len(devices)))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Add(1)
		go func(i int, d map[string]any) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			online, latency := probe(dstr(d, "address"))
			out := clone(d)
			out["online"] = online
			if latency != nil {
				out["latency_ms"] = *latency
			} else {
				out["latency_ms"] = nil
			}
			results[i] = out
		}(i, d)
	}
	wg.Wait()
	return results
}

// HostsExport renders the device book as /etc/hosts lines (MagicDNS-lite).
func HostsExport(path, domain string) string {
	if domain == "" {
		domain = "ygg"
	}
	lines := []string{
		"# Ratatoskr device book",
		"# Generated for local name resolution. Paste into /etc/hosts.",
	}
	for _, d := range load(path) {
		host := strings.ToLower(strings.ReplaceAll(dstr(d, "name"), " ", "-"))
		lines = append(lines, dstr(d, "address")+"\t"+host+" "+host+"."+domain)
	}
	return strings.Join(lines, "\n") + "\n"
}

func setDefault(d map[string]any, k string, v any) {
	if _, ok := d[k]; !ok {
		d[k] = v
	}
}

func clone(d map[string]any) map[string]any {
	out := make(map[string]any, len(d)+2)
	for k, v := range d {
		out[k] = v
	}
	return out
}
