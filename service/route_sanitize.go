package service

import (
	"encoding/json"
	"strconv"
)

// routeRuleTarget reports the outbound tag a routing rule sends traffic to and
// whether the rule is a routing rule at all. Only the top-level rule carries
// the action: the sub-rules of a logical rule are pure matchers. The action set
// mirrors routeReferences, so a rule the deletion guard considers a reference
// is exactly a rule the sanitiser considers a target.
func routeRuleTarget(raw json.RawMessage) (string, bool) {
	var rule struct {
		Action   string `json:"action"`
		Outbound string `json:"outbound"`
	}
	if json.Unmarshal(raw, &rule) != nil {
		return "", false
	}
	switch rule.Action {
	case "", "route", "bypass":
		return rule.Outbound, true
	}
	return "", false
}

// routeTargetTags collects every tag a rule may legitimately name: outbounds
// and endpoints. An endpoint is dialable from a rule just like an outbound.
func routeTargetTags(config *SingBoxConfig) map[string]struct{} {
	tags := make(map[string]struct{}, len(config.Outbounds)+len(config.Endpoints))
	for _, list := range [][]json.RawMessage{config.Outbounds, config.Endpoints} {
		for _, item := range list {
			var fields struct {
				Tag string `json:"tag"`
			}
			if json.Unmarshal(item, &fields) == nil && fields.Tag != "" {
				tags[fields.Tag] = struct{}{}
			}
		}
	}
	return tags
}

// sanitizeRouteReferences drops route rules, and a route final, that send
// traffic to a tag no outbound or endpoint answers to. sing-box refuses to
// build a box in that state ("outbound not found: ..."), which left the panel
// stuck in its start-core cooldown for as long as the stale rule stayed: an
// outbound removed before 1.6.10 could leave such a rule behind, and deletes
// are now refused while a reference exists.
//
// The stored config is left untouched. This only shapes the config handed to
// the core, so a rule filtered out here is still visible in the panel and comes
// back should an outbound with that tag be created again.
//
// It returns one "<where> -> <tag>" line per dropped reference, ordered as the
// route declares them; the slice is empty when nothing was dangling.
func sanitizeRouteReferences(config *SingBoxConfig) []string {
	if len(config.Route) == 0 {
		return nil
	}
	var route map[string]json.RawMessage
	if err := json.Unmarshal(config.Route, &route); err != nil {
		// A route the panel cannot read is left for sing-box to judge.
		return nil
	}
	known := routeTargetTags(config)

	var dropped []string

	_, dropFinal := route["final"]
	if dropFinal {
		var final string
		if json.Unmarshal(route["final"], &final) != nil || final == "" {
			dropFinal = false
		} else if _, exists := known[final]; exists {
			dropFinal = false
		} else {
			dropped = append(dropped, "route.final -> "+final)
		}
	}

	var rules []json.RawMessage
	dropRules := false
	if raw, ok := route["rules"]; ok {
		if json.Unmarshal(raw, &rules) != nil {
			// Unreadable rules list: leave it alone.
			rules = nil
		} else {
			for i, rawRule := range rules {
				target, isRoute := routeRuleTarget(rawRule)
				if !isRoute || target == "" {
					continue
				}
				if _, exists := known[target]; !exists {
					dropped = append(dropped, "route.rules["+strconv.Itoa(i)+"] -> "+target)
					dropRules = true
				}
			}
		}
	}

	if len(dropped) == 0 {
		return nil
	}

	// Build the new values before touching the route, so a marshal failure
	// cannot leave it half rewritten.
	var keptRules json.RawMessage
	if dropRules {
		kept := make([]json.RawMessage, 0, len(rules))
		for _, rawRule := range rules {
			target, isRoute := routeRuleTarget(rawRule)
			if isRoute && target != "" {
				if _, exists := known[target]; !exists {
					continue
				}
			}
			kept = append(kept, rawRule)
		}
		encoded, err := json.Marshal(kept)
		if err != nil {
			return nil
		}
		keptRules = encoded
	}
	if dropFinal {
		delete(route, "final")
	}
	if dropRules {
		route["rules"] = keptRules
	}
	encodedRoute, err := json.Marshal(route)
	if err != nil {
		return nil
	}
	config.Route = encodedRoute
	return dropped
}
