package cascaderuntime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

const (
	defaultCascadeMark     = 0x1cac
	defaultCascadeTable    = 1000
	defaultCascadePriority = 1000
	defaultProbeMarkBase   = 0x2000
	cascadeTableName       = "avari_cascade"
)

// LinuxDriver programs IPv4 policy routing and nftables marking for
// forwarded packets (AWG). Locally generated host traffic is intentionally
// left outside the cascade classifier so management/control-plane traffic
// (SSH, HTTPS/API, DNS replies, updates) can never be routed into a
// fail-closed blackhole. Hy2/Mieru classify app-level flows via Router.
// Domain-suffix rules cannot be expressed at L3 and are left to the
// fail-closed default.
type LinuxDriver struct {
	mu              sync.Mutex
	mark            int
	table           int
	priority        int
	closed          bool
	exits           []ExitConfig
	policyKey       string
	directFile      string
	clientInterface string
}

func NewLinuxDriver(cfg FileConfig) *LinuxDriver {
	return &LinuxDriver{mark: defaultCascadeMark, table: defaultCascadeTable, priority: defaultCascadePriority, exits: append([]ExitConfig(nil), cfg.Exits...), directFile: cfg.DirectIPListFile, clientInterface: cfg.ClientInterface}
}

func runCommand(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

func runCommandInput(ctx context.Context, input string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

func commandOutput(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func parsePortSpec(value string) (string, error) {
	value = strings.TrimSpace(value)
	if lo, hi, ok := strings.Cut(value, "-"); ok {
		a, err1 := strconv.Atoi(lo)
		b, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
			return "", cascade.ErrInvalid
		}
		return fmt.Sprintf("%d-%d", a, b), nil
	}
	a, err := strconv.Atoi(value)
	if err != nil || a < 1 || a > 65535 {
		return "", cascade.ErrInvalid
	}
	return strconv.Itoa(a), nil
}

func markAction(action cascade.Action, mark int) string {
	if action == cascade.Direct {
		return "meta mark set 0"
	}
	return "meta mark set " + strconv.Itoa(mark)
}

func (d *LinuxDriver) policyRules(policy cascade.Policy, mark int) []string {
	var rules []string
	for _, rule := range policy.Rules {
		action := markAction(rule.Action, mark)
		switch rule.Kind {
		case "ip-cidr":
			value := strings.TrimSpace(rule.Value)
			if _, err := parsePrefix(value); err != nil {
				continue
			}
			rules = append(rules, "ip daddr "+value+" "+action+" return")
		case "transport":
			transport := strings.ToLower(strings.TrimSpace(rule.Value))
			if transport != "tcp" && transport != "udp" {
				continue
			}
			rules = append(rules, "meta l4proto "+transport+" "+action+" return")
		case "port":
			port, err := parsePortSpec(rule.Value)
			if err != nil {
				continue
			}
			rules = append(rules, "meta l4proto tcp tcp dport "+port+" "+action+" return")
			rules = append(rules, "meta l4proto udp udp dport "+port+" "+action+" return")
		case "domain-suffix":
			// L3 nftables cannot match DNS names. Unmatched traffic takes the
			// fail-closed Cascade default below.
		}
	}
	return rules
}

func parsePrefix(value string) (string, error) {
	// Keep validation aligned with cascade.Policy.Validate without importing
	// netip twice in the generated script path.
	if !strings.Contains(value, "/") {
		return "", cascade.ErrInvalid
	}
	return value, nil
}

func (d *LinuxDriver) policyScript(policy cascade.Policy, mark int) string {
	var b strings.Builder
	// Keep the replace in one nft transaction: if loading the new table
	// fails, the kernel keeps the previous table intact instead of leaving
	// cascade traffic unmarked (which would fail open to WAN).
	b.WriteString("table inet " + cascadeTableName + " {}\n")
	b.WriteString("delete table inet " + cascadeTableName + "\n")
	b.WriteString("table inet " + cascadeTableName + " {\n")
	b.WriteString(" set domain_direct_v4 { type ipv4_addr; flags timeout; }\n")
	b.WriteString(" set domain_cascade_v4 { type ipv4_addr; flags timeout; }\n")
	b.WriteString(" set ru_direct_v4 { type ipv4_addr; flags interval; auto-merge; }\n")
	b.WriteString(" chain classify {\n")
	b.WriteString("  ip daddr @domain_direct_v4 meta mark set 0 return\n")
	b.WriteString("  ip daddr @domain_cascade_v4 meta mark set " + strconv.Itoa(mark) + " return\n")
	for _, rule := range d.policyRules(policy, mark) {
		b.WriteString("  " + rule + "\n")
	}
	b.WriteString("  ip daddr @ru_direct_v4 meta mark set 0 return\n")
	b.WriteString("  meta mark set " + strconv.Itoa(mark) + " return\n")
	b.WriteString(" }\n")
	b.WriteString(" chain prerouting {\n")
	b.WriteString("  type filter hook prerouting priority mangle; policy accept;\n")
	if d.clientInterface != "" {
		b.WriteString("  iifname \"" + d.clientInterface + "\" jump classify\n")
	} else {
		b.WriteString("  jump classify\n")
	}
	b.WriteString(" }\n")
	b.WriteString("}\n")
	return b.String()
}

func parseRuleMark(raw string) (int, bool) {
	raw = strings.TrimSpace(strings.SplitN(raw, "/", 2)[0])
	value, err := strconv.ParseInt(raw, 0, 64)
	if err != nil {
		return 0, false
	}
	return int(value), true
}

func rulePresent(output string, mark, table int) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		hasMark, hasLookup := false, false
		for i := 0; i+1 < len(fields); i++ {
			switch fields[i] {
			case "fwmark":
				if v, ok := parseRuleMark(fields[i+1]); ok && v == mark {
					hasMark = true
				}
			case "lookup":
				if fields[i+1] == strconv.Itoa(table) {
					hasLookup = true
				}
			}
		}
		if hasMark && hasLookup {
			return true
		}
	}
	return false
}

// ensureRule adds the rule only when it is absent. It never deletes the old
// rule first, so a failure or crash cannot leave marked traffic unclassified.
func (d *LinuxDriver) ensureRule(ctx context.Context, mark, table, priority int) error {
	out, err := commandOutput(ctx, "ip", "-4", "rule", "show")
	if err == nil && rulePresent(out, mark, table) {
		return nil
	}
	return runCommand(ctx, "ip", "-4", "rule", "add", "fwmark", strconv.Itoa(mark), "lookup", strconv.Itoa(table), "priority", strconv.Itoa(priority))
}

func (d *LinuxDriver) policyScriptWithList(policy cascade.Policy, mark int) (string, error) {
	script := d.policyScript(policy, mark)
	if d.directFile == "" {
		return script, nil
	}
	var prefixes []string
	f, err := os.Open(filepath.Clean(d.directFile))
	if err != nil {
		if os.IsNotExist(err) {
			return script, nil
		}
		return "", err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	seen := map[string]bool{}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, err := netip.ParsePrefix(line)
		if err != nil || !p.Addr().Is4() || p.Addr().Is4In6() || p.Masked() != p {
			continue
		}
		value := p.String()
		if seen[value] {
			continue
		}
		seen[value] = true
		prefixes = append(prefixes, value)
		if len(prefixes) > 20000 {
			return "", errors.New("direct IP list is too large")
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(script)
	for start := 0; start < len(prefixes); start += 400 {
		end := start + 400
		if end > len(prefixes) {
			end = len(prefixes)
		}
		b.WriteString("add element inet " + cascadeTableName + " ru_direct_v4 { " + strings.Join(prefixes[start:end], ", ") + " }\n")
	}
	return b.String(), nil
}

func (d *LinuxDriver) applyPolicy(ctx context.Context, policy cascade.Policy) error {
	raw, _ := json.Marshal(policy)
	key := string(raw)
	if d.policyKey != key {
		script, err := d.policyScriptWithList(policy, d.mark)
		if err != nil {
			return err
		}
		if err := runCommandInput(ctx, script, "nft", "-f", "-"); err != nil {
			return err
		}
		d.policyKey = key
	}
	return d.ensureRule(ctx, d.mark, d.table, d.priority)
}

// Verify checks the kernel datapath against the confirmed state. On mismatch
// it invalidates the cached policy so the next apply reinstalls the table.
func (d *LinuxDriver) Verify(ctx context.Context, activeExit string, exit ExitConfig, policy cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	raw, _ := json.Marshal(policy)
	if d.policyKey != string(raw) {
		d.policyKey = ""
		return errors.New("cascade policy is not installed")
	}
	fail := func(err error) error {
		d.policyKey = ""
		return err
	}
	if _, err := commandOutput(ctx, "nft", "list", "table", "inet", cascadeTableName); err != nil {
		return fail(err)
	}
	rules, err := commandOutput(ctx, "ip", "-4", "rule", "show")
	if err != nil || !rulePresent(rules, d.mark, d.table) {
		if err == nil {
			err = errors.New("cascade mark rule is missing")
		}
		return fail(err)
	}
	routes, err := commandOutput(ctx, "ip", "-4", "route", "show", "table", strconv.Itoa(d.table))
	if err != nil {
		return fail(err)
	}
	if activeExit == "" || exit.ID == "" {
		if !strings.Contains(routes, "blackhole") || !strings.Contains(routes, "default") {
			return fail(errors.New("cascade fail-closed route is missing"))
		}
		return nil
	}
	if exit.Interface == "" || strings.Contains(routes, "blackhole") || !strings.Contains(routes, "default") || !strings.Contains(routes, "dev "+exit.Interface) {
		return fail(errors.New("cascade active exit route is missing"))
	}
	return nil
}

func (d *LinuxDriver) configureProbeRoutes(ctx context.Context) error {
	for i, ex := range d.exits {
		if ex.ProbeMark == 0 {
			continue
		}
		u, err := url.Parse(ex.ProbeURL)
		if err != nil {
			continue
		}
		host := u.Hostname()
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() == nil {
			continue
		}
		table := 2000 + i + 1
		if err := d.ensureRule(ctx, ex.ProbeMark, table, 900+i); err != nil {
			return err
		}
		if err := runCommand(ctx, "ip", "-4", "route", "replace", ip.To4().String()+"/32", "dev", ex.Interface, "table", strconv.Itoa(table)); err != nil {
			return err
		}
	}
	return nil
}

func (d *LinuxDriver) Apply(ctx context.Context, activeExit string, exit ExitConfig, policy cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || activeExit == "" || exit.ID != activeExit || exit.Interface == "" {
		return cascade.ErrInvalid
	}
	if err := d.configureProbeRoutes(ctx); err != nil {
		return err
	}
	if err := d.applyPolicy(ctx, policy); err != nil {
		return err
	}
	args := []string{"-4", "route", "replace", "default"}
	if exit.Gateway != "" {
		args = append(args, "via", exit.Gateway)
	}
	args = append(args, "dev", exit.Interface, "table", strconv.Itoa(d.table))
	return runCommand(ctx, "ip", args...)
}

func (d *LinuxDriver) FailClosed(ctx context.Context, policy cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	if err := d.configureProbeRoutes(ctx); err != nil {
		return err
	}
	if err := d.applyPolicy(ctx, policy); err != nil {
		return err
	}
	return runCommand(ctx, "ip", "-4", "route", "replace", "blackhole", "default", "table", strconv.Itoa(d.table))
}

func (d *LinuxDriver) SetDomainIP(ctx context.Context, ip netip.Addr, action cascade.Action, ttl time.Duration) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || !ip.IsValid() {
		return nil
	}
	ip = ip.Unmap()
	if !ip.Is4() {
		return nil
	}
	set := "domain_direct_v4"
	other := "domain_cascade_v4"
	if action == cascade.Cascade {
		set, other = other, set
	}
	seconds := int(ttl / time.Second)
	if seconds < 1 {
		seconds = 60
	}
	_ = exec.CommandContext(ctx, "nft", "delete", "element", "inet", cascadeTableName, other, "{", ip.String(), "}").Run()
	return runCommand(ctx, "nft", "add", "element", "inet", cascadeTableName, set, "{", ip.String(), "timeout", strconv.Itoa(seconds)+"s", "}")
}

func (d *LinuxDriver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	d.policyKey = ""
	ctx := context.Background()
	_ = exec.CommandContext(ctx, "nft", "delete", "table", "inet", cascadeTableName).Run()
	_ = exec.CommandContext(ctx, "ip", "-4", "rule", "del", "fwmark", strconv.Itoa(d.mark), "lookup", strconv.Itoa(d.table)).Run()
	_ = exec.CommandContext(ctx, "ip", "-4", "route", "flush", "table", strconv.Itoa(d.table)).Run()
	for i, ex := range d.exits {
		if ex.ProbeMark != 0 {
			table := 2000 + i + 1
			_ = exec.CommandContext(ctx, "ip", "-4", "rule", "del", "fwmark", strconv.Itoa(ex.ProbeMark), "lookup", strconv.Itoa(table)).Run()
			_ = exec.CommandContext(ctx, "ip", "-4", "route", "flush", "table", strconv.Itoa(table)).Run()
		}
	}
	return nil
}

var _ = errors.New
