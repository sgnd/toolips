package webx

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"time"
)

// Robots is what a robots.txt says to one user agent.
type Robots struct {
	rules []robotsRule
	// Delay is the Crawl-delay of the group, 0 when none is given.
	Delay time.Duration
	// Sitemaps are the Sitemap lines, for every agent.
	Sitemaps []string
}

type robotsRule struct {
	allow   bool
	pattern string
}

// maxRobotsLines is the most lines of a robots.txt that are read.
const maxRobotsLines = 10000

// ParseRobots reads a robots.txt (RFC 9309) for agent: the rules of the
// group that names agent, else of the group for *. Matching of the agent
// name ignores case.
func ParseRobots(body []byte, agent string) Robots {
	agent = strings.ToLower(agent)
	type group struct {
		agents []string
		rules  []robotsRule
		delay  time.Duration
	}
	var groups []*group
	var cur *group
	var r Robots
	inAgents := false
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for lines := 0; sc.Scan() && lines < maxRobotsLines; lines++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "user-agent":
			if !inAgents || cur == nil {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(val))
			inAgents = true
			continue
		case "allow", "disallow":
			if cur != nil && val != "" {
				cur.rules = append(cur.rules, robotsRule{allow: key == "allow", pattern: val})
			}
		case "crawl-delay":
			if cur != nil {
				if s, err := strconv.ParseFloat(val, 64); err == nil && s > 0 && s < 86400 {
					cur.delay = time.Duration(s * float64(time.Second))
				}
			}
		case "sitemap":
			if len(r.Sitemaps) < 50 {
				r.Sitemaps = append(r.Sitemaps, val)
			}
		}
		inAgents = false
	}
	var star *group
	for _, g := range groups {
		for _, a := range g.agents {
			if a != "*" && a != "" && strings.HasPrefix(agent, a) {
				r.rules, r.Delay = g.rules, g.delay
				return r
			}
			if a == "*" && star == nil {
				star = g
			}
		}
	}
	if star != nil {
		r.rules, r.Delay = star.rules, star.delay
	}
	return r
}

// Allowed says whether the path (with its query) may be fetched: the
// longest pattern that matches decides, and allow wins a tie.
func (r Robots) Allowed(path string) bool {
	if path == "" {
		path = "/"
	}
	if path == "/robots.txt" {
		return true
	}
	best, allow := -1, true
	for _, rule := range r.rules {
		if !robotsMatch(rule.pattern, path) {
			continue
		}
		if n := len(rule.pattern); n > best || (n == best && rule.allow) {
			best, allow = n, rule.allow
		}
	}
	return allow
}

// robotsMatch matches path against a robots.txt pattern: * is any run of
// characters, a $ at the end anchors the end of the path.
func robotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	pattern = strings.TrimSuffix(pattern, "$")
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	pos := len(parts[0])
	for _, part := range parts[1:] {
		i := strings.Index(path[pos:], part)
		if i < 0 {
			return false
		}
		pos += i + len(part)
	}
	if !anchored {
		return true
	}
	if len(parts) > 1 {
		return strings.HasSuffix(path, parts[len(parts)-1])
	}
	return pos == len(path)
}
