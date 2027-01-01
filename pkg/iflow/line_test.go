package iflow

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// lineModel is a flow of steps named by their ID; flows are "a>b" or "a>b:condition".
func lineModel(steps, flows string) []byte {
	var b strings.Builder
	b.WriteString(`<definitions><process id="P">`)
	for _, s := range strings.Fields(steps) {
		tag := map[byte]string{'s': "startEvent", 'e': "endEvent", 'r': "exclusiveGateway"}[s[0]]
		if tag == "" {
			tag = "callActivity"
		}
		fmt.Fprintf(&b, `<%s id="%s" name="%s"/>`, tag, s, s)
	}
	for i, f := range strings.Fields(flows) {
		way, cond, _ := strings.Cut(f, ":")
		from, to, _ := strings.Cut(way, ">")
		fmt.Fprintf(&b, `<sequenceFlow id="F%d" sourceRef="%s" targetRef="%s"><conditionExpression>%s</conditionExpression></sequenceFlow>`, i, from, to, cond)
	}
	b.WriteString(`</process></definitions>`)
	return []byte(b.String())
}

func lineText(steps []LineStep) string {
	var out []string
	for _, s := range steps {
		t := s.ID
		if s.Kind == "goto" {
			t = "^" + t
		}
		if len(s.Branches) > 0 {
			var ways []string
			for _, w := range s.Branches {
				ways = append(ways, lineText(w.Steps))
			}
			t += "(" + strings.Join(ways, " | ") + ")"
		}
		out = append(out, t)
	}
	return strings.Join(out, " ")
}

func TestLineFollowsTheMessage(t *testing.T) {
	for _, c := range []struct{ name, steps, flows, want string }{
		{"in the order of the way, not of the model", "e b a s", "s>a a>b b>e", "s a b e"},
		{"ways that meet", "s r a b c e", "s>r r>a:x r>b a>c b>c c>e", "s r(a | b) c e"},
		{"a way past the others", "s r a c e", "s>r r>a r>c a>c c>e", "s r(a | ) c e"},
		{"ways that end alone", "s r a e1 b e2", "s>r r>a r>b a>e1 b>e2", "s r(a e1 | b e2)"},
		{"one ends, two meet", "s r a b c e e1", "s>r r>a r>b r>e1 a>c b>c c>e", "s r(a | b | e1) c e"},
		{"one router in another", "s r1 r2 a b c d e", "s>r1 r1>r2 r1>c r2>a r2>b a>d b>d c>d d>e", "s r1(r2(a | b) | c) d e"},
		{"a way back", "s a r b e", "s>a a>r r>a r>b b>e", "s a r(^a | b e)"},
		{"a step nothing leads to", "s a e lost", "s>a a>e", "s a e lost"},
		{"a circle alone", "s e a b", "s>e a>b b>a", "s e a b ^a"},
	} {
		got, err := Line(lineModel(c.steps, c.flows))
		if err != nil {
			t.Fatal(err)
		}
		if text := lineText(got[0].Steps); len(got) != 1 || text != c.want {
			t.Errorf("%s: %q, want %q", c.name, text, c.want)
		}
	}
}

func TestLineOfRealModels(t *testing.T) {
	models := map[string][]byte{"demo": []byte(readDemoFlow(t))}
	for _, f := range []string{"-16.iflw", "-30.iflw", "-45.iflw"} {
		if data, err := os.ReadFile(f); err == nil {
			models[f] = data
		}
	}
	for name, data := range models {
		m, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		line, err := Line(data)
		if err != nil {
			t.Fatal(err)
		}
		count := map[string]int{}
		adapters := 0
		var walk func([]LineStep)
		walk = func(steps []LineStep) {
			for _, s := range steps {
				if s.Kind != "goto" {
					count[s.ID]++
					adapters += len(s.Adapters)
				}
				for _, b := range s.Branches {
					walk(b.Steps)
				}
			}
		}
		for _, p := range line {
			walk(p.Steps)
		}
		for id, e := range m.Elements {
			if want := map[bool]int{true: 0, false: 1}[containerTags[e.Tag]]; count[id] != want {
				t.Errorf("%s: %s %s stands %d times in the line", name, e.Tag, id, count[id])
			}
		}
		if adapters != len(m.Adapters) {
			t.Errorf("%s: %d of %d adapters", name, adapters, len(m.Adapters))
		}
		if line[0].Kind != "main" {
			t.Errorf("%s: begins with %s", name, line[0].Kind)
		}
	}
}
