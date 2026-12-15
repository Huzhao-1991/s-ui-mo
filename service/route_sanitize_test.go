package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func sanitizeInput(t *testing.T, raw string) (SingBoxConfig, []string) {
	t.Helper()
	var config SingBoxConfig
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	dropped := sanitizeRouteReferences(&config)
	return config, dropped
}

func rulesOf(t *testing.T, config SingBoxConfig) []map[string]json.RawMessage {
	t.Helper()
	route := routeOf(t, config)
	raw, ok := route["rules"]
	if !ok {
		t.Fatalf("route has no rules key: %s", config.Route)
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("rules is not an array: %s", config.Route)
	}
	rules := make([]map[string]json.RawMessage, 0, len(list))
	encoded, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// The incident this guards against: a route rule left behind by a deleted
// outbound kept sing-box from starting, and the panel retried it once per
// cooldown forever.
func TestSanitizeRouteDropsMissingOutboundRule(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [
			{"inbound": ["anytls-De01"], "auth_user": ["De001"], "action": "route", "outbound": "relay-zuboa9"},
			{"domain": ["example.com"], "outbound": "direct"}
		]}
	}`)

	want := []string{"route.rules[0] -> relay-zuboa9"}
	if !reflect.DeepEqual(dropped, want) {
		t.Fatalf("dropped = %v, want %v", dropped, want)
	}
	rules := rulesOf(t, config)
	if len(rules) != 1 {
		t.Fatalf("expected one rule to survive, got %s", config.Route)
	}
	if string(rules[0]["outbound"]) != `"direct"` {
		t.Errorf("wrong rule survived: %v", rules[0])
	}
}

// A dangling rule in the middle must not disturb the order or the content of
// the rules around it.
func TestSanitizeRoutePreservesKeptRulesVerbatim(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [
			{"inbound": ["in-a"], "outbound": "direct"},
			{"domain_suffix": ["gone.test"], "action": "route", "outbound": "gone"},
			{"type": "logical", "mode": "and", "rules": [{"port": 443}, {"network": "tcp"}], "action": "route", "outbound": "direct"}
		]}
	}`)

	if !reflect.DeepEqual(dropped, []string{"route.rules[1] -> gone"}) {
		t.Fatalf("dropped = %v", dropped)
	}
	rules := rulesOf(t, config)
	if len(rules) != 2 {
		t.Fatalf("expected two rules to survive, got %s", config.Route)
	}
	if string(rules[0]["inbound"]) != `["in-a"]` {
		t.Errorf("first rule changed: %v", rules[0])
	}
	if string(rules[1]["type"]) != `"logical"` || string(rules[1]["mode"]) != `"and"` {
		t.Errorf("logical rule changed: %v", rules[1])
	}
}

// When everything is dangling the rules key must stay an empty array, not
// become null, which sing-box would reject.
func TestSanitizeRouteDropsEveryRule(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [{"outbound": "gone-a"}, {"outbound": "gone-b"}]}
	}`)

	want := []string{"route.rules[0] -> gone-a", "route.rules[1] -> gone-b"}
	if !reflect.DeepEqual(dropped, want) {
		t.Fatalf("dropped = %v, want %v", dropped, want)
	}
	if !strings.Contains(string(config.Route), `"rules":[]`) {
		t.Errorf("expected an empty rules array, got %s", config.Route)
	}
}

// A final that names a missing outbound fails the start just as surely as a
// rule does.
func TestSanitizeRouteDropsMissingFinal(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {
			"final": "gone",
			"default_domain_resolver": "local",
			"rules": [{"outbound": "direct"}]
		}
	}`)

	if !reflect.DeepEqual(dropped, []string{"route.final -> gone"}) {
		t.Fatalf("dropped = %v", dropped)
	}
	route := routeOf(t, config)
	if _, exists := route["final"]; exists {
		t.Errorf("final must be removed: %s", config.Route)
	}
	if route["default_domain_resolver"] != "local" {
		t.Errorf("other route keys must survive: %s", config.Route)
	}
	if len(rulesOf(t, config)) != 1 {
		t.Errorf("rules must survive: %s", config.Route)
	}
}

// Actions other than routing carry an outbound of their own or none at all;
// they must be left alone even if the tag looks missing.
func TestSanitizeRouteLeavesNonRoutingActionsAlone(t *testing.T) {
	raw := `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [
			{"domain": ["ads.test"], "action": "reject"},
			{"port": 53, "action": "hijack-dns"},
			{"sniffer": ["http"], "action": "sniff"},
			{"outbound": "direct"}
		]}
	}`
	config, dropped := sanitizeInput(t, raw)

	if len(dropped) != 0 {
		t.Fatalf("nothing should be dropped, got %v", dropped)
	}
	if len(rulesOf(t, config)) != 4 {
		t.Errorf("rules changed: %s", config.Route)
	}
}

// Without a dangling reference the route is handed on untouched, byte for
// byte, so untouched configs cannot drift through the sanitiser.
func TestSanitizeRouteLeavesHealthyRouteUntouched(t *testing.T) {
	const route = `{"final":"direct","rules":[{"inbound":["in-a"],"action":"route","outbound":"out-block"},{"domain":["example.com"],"outbound":"direct"}]}`
	raw := `{
		"outbounds": [{"type": "direct", "tag": "direct"}, {"type": "block", "tag": "out-block"}],
		"route": ` + route + `
	}`
	config, dropped := sanitizeInput(t, raw)
	if len(dropped) != 0 {
		t.Fatalf("nothing should be dropped, got %v", dropped)
	}
	if string(config.Route) != route {
		t.Errorf("healthy route was rewritten: %s", config.Route)
	}
}

// Rules may target an endpoint (wireguard, openvpn) as well as an outbound.
func TestSanitizeRouteAcceptsEndpointTags(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"endpoints": [{"type": "wireguard", "tag": "wg-home"}],
		"route": {"rules": [{"outbound": "wg-home"}], "final": "wg-home"}
	}`)

	if len(dropped) != 0 {
		t.Fatalf("endpoint tag must count as known, got %v", dropped)
	}
	route := routeOf(t, config)
	if route["final"] != "wg-home" {
		t.Errorf("final changed: %s", config.Route)
	}
}

// Only the top-level rule carries the action; the sub-rules of a logical rule
// are pure matchers and never hold an outbound of their own.
func TestSanitizeRouteIgnoresLogicalSubRules(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [
			{"type": "logical", "mode": "or", "rules": [{"port": 22}, {"protocol": "ssh"}], "action": "route", "outbound": "direct"}
		]}
	}`)

	if len(dropped) != 0 {
		t.Fatalf("nothing should be dropped, got %v", dropped)
	}
	if len(rulesOf(t, config)) != 1 {
		t.Errorf("logical rule changed: %s", config.Route)
	}
}

// A rule that names no outbound at all is not a dangling reference.
func TestSanitizeRouteKeepsOutboundlessRules(t *testing.T) {
	config, dropped := sanitizeInput(t, `{
		"outbounds": [{"type": "direct", "tag": "direct"}],
		"route": {"rules": [{"domain": ["example.com"]}, {"action": "route", "outbound": "direct"}]}
	}`)

	if len(dropped) != 0 {
		t.Fatalf("nothing should be dropped, got %v", dropped)
	}
	if len(rulesOf(t, config)) != 2 {
		t.Errorf("rules changed: %s", config.Route)
	}
}

// A route the panel cannot read is sing-box's problem, not ours.
func TestSanitizeRouteLeavesUnreadableRouteAlone(t *testing.T) {
	for name, route := range map[string]string{
		"not an object":   `[]`,
		"rules not array": `{"rules": {"outbound": "gone"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var config SingBoxConfig
			if err := json.Unmarshal([]byte(`{"outbounds": [{"type": "direct", "tag": "direct"}]}`), &config); err != nil {
				t.Fatal(err)
			}
			config.Route = json.RawMessage(route)
			if dropped := sanitizeRouteReferences(&config); len(dropped) != 0 {
				t.Fatalf("nothing should be dropped, got %v", dropped)
			}
			if string(config.Route) != route {
				t.Errorf("unreadable route was rewritten: %s", config.Route)
			}
		})
	}
}

func TestSanitizeRouteWithoutRouteKey(t *testing.T) {
	var config SingBoxConfig
	if err := json.Unmarshal([]byte(`{"outbounds": [{"type": "direct", "tag": "direct"}]}`), &config); err != nil {
		t.Fatal(err)
	}
	if dropped := sanitizeRouteReferences(&config); len(dropped) != 0 {
		t.Fatalf("nothing should be dropped, got %v", dropped)
	}
}
