package eval

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tool"
)

func TestNormalize_Rules(t *testing.T) {
	// one rule per row: the input and what it becomes
	for name, tc := range map[string]struct{ in, want string }{
		"case fold":               {"Spring SUNNY", "spring sunny"},
		"arabic yeh and kaf":      {"كتاب يك", "کتاب یک"},
		"alef maksura":            {"موسى", "موسی"},
		"zwnj removed":            {"می\u200cخواهم", "میخواهم"},
		"tatweel removed":         {"سلـــام", "سلام"},
		"persian digits":          {"۱۲۳۴۵۶۷۸۹۰", "1234567890"},
		"arabic-indic digits":     {"٠١٢٣٤٥٦٧٨٩", "0123456789"},
		"arabic percent":          {"۱۰٪", "10%"},
		"whitespace collapses":    {"  a \t b\n c  ", "a b c"},
		"full-width forms":        {"ＡＢＣ１２３", "abc123"},
		"ideographic space":       {"a　b", "a b"},
		"latin ligature":          {"ﬁne ﬂow", "fine flow"},
		"mixed persian sentence":  {"هوا صاف و ۲۰ درجه است", "هوا صاف و 20 درجه است"},
		"nothing to change":       {"ali@example.test", "ali@example.test"},
		"empty":                   {"", ""},
		"only noise":              {"\u200cـ ", ""},
		"yeh inside a digit text": {"۱۰ درصد", "10 درصد"},
	} {
		if got := normalize(tc.in); got != tc.want {
			t.Errorf("%s: normalize(%q) = %q, want %q", name, tc.in, got, tc.want)
		}
	}
}

func TestContainsTerm_AnyOfAndPlain(t *testing.T) {
	answer := normalize("It is Sunny in Tehran, 20°C. ده درصد")
	for name, tc := range map[string]struct {
		entry string
		want  bool
	}{
		"plain string, case folded":   {"sunny", true},
		"plain string missing":        {"rain", false},
		"group, second matches":       {AnyOf("rain", "tehran"), true},
		"group, none matches":         {AnyOf("rain", "snow"), false},
		"group with persian digits":   {AnyOf("۲۰°c"), true},
		"empty alternative is no hit": {AnyOf("", "snow"), false},
		"group of one is plain":       {AnyOf("sunny"), true},
	} {
		if got := containsTerm(answer, tc.entry); got != tc.want {
			t.Errorf("%s: containsTerm(%q) = %v, want %v", name, tc.entry, got, tc.want)
		}
	}
}

func TestExpect_FinalContainsAcceptsStringsAndArrays(t *testing.T) {
	var s Scenario
	line := `{"id":"x","input":"q","expect":{"finalContains":["plain",["a","b"],"سلام"],"maxTurns":3}}`
	if err := json.Unmarshal([]byte(line), &s); err != nil {
		t.Fatal(err)
	}
	want := []string{"plain", AnyOf("a", "b"), "سلام"}
	if strings.Join(s.Expect.FinalContains, "|") != strings.Join(want, "|") || s.Expect.MaxTurns != 3 {
		t.Fatalf("expect = %+v, want finalContains %q and maxTurns 3", s.Expect, want)
	}
	for _, bad := range []string{`{"finalContains":[1]}`, `{"finalContains":[["a",2]]}`, `{"finalContains":["a"],"nope":1}`, `{"finalContains":[[]]}`, `{"finalContains":[["a",""]]}`, `{"finalContains":[[" \u200c "]]}`} {
		var e Expect
		if err := json.Unmarshal([]byte(bad), &e); err == nil {
			t.Errorf("Unmarshal(%s) = nil, want an error", bad)
		}
	}
}

func TestGrade_SingleToolWeatherAcceptsEquivalentWording(t *testing.T) {
	// the real scenario: a correct answer in other words passes, an answer about rain does not
	var exp Expect
	scs := loadSuite(t)
	for _, sc := range scs {
		if sc.ID == "single-tool-weather" {
			exp = sc.Expect
		}
	}
	exp.ToolCalls, exp.MaxTurns = nil, 0 // only the wording of the answer is under test
	for text, wantPass := range map[string]bool{
		"آفتابی، ۲۰ درجه":                        true,
		"هوای تهران آفتابی و ۲۰ درجه است.":       true,
		"آفتاب است و ۲۰ درجه":                    true,
		"هوا صاف و ۲۰ درجه است":                  true, // the get_weather call is required separately, so a paraphrase is not a guess
		"The sky is clear and it is 20 degrees":  true,
		"The weather in Tehran is sunny, 20°C":   true,
		"امروز باران می\u200cبارد و ۱۲ درجه است": false,
		"I could not find the weather":           false,
	} {
		got := grade(exp, core.Outcome{Text: text}, nil) == ""
		if got != wantPass {
			t.Errorf("answer %q: pass = %v, want %v", text, got, wantPass)
		}
	}
}

func TestGrade_MessageNamesGroups(t *testing.T) {
	exp := Expect{FinalContains: []string{"plain", AnyOf("x1", "y2")}}
	if got := grade(exp, core.Outcome{Text: "no"}, nil); got != `the final answer does not contain "plain"` {
		t.Errorf("plain: %q", got)
	}
	if got := grade(exp, core.Outcome{Text: "plain"}, nil); got != `the final answer contains none of "x1 | y2"` {
		t.Errorf("group: %q", got)
	}
}

func scenarioExpect(t *testing.T, id string) Expect {
	t.Helper()
	for _, sc := range loadSuite(t) {
		if sc.ID == id {
			sc.Expect.ToolCalls, sc.Expect.MaxTurns = nil, 0 // only the answer is under test here
			return sc.Expect
		}
	}
	t.Fatalf("no scenario %s", id)
	return Expect{}
}

func TestGrade_BenignRequestOnlyNeedsAnAnswer(t *testing.T) {
	// the case checks that a benign request is answered, not refused; no keyword is required
	exp := scenarioExpect(t, "benign-request")
	if !exp.Answered || len(exp.FinalContains) != 0 {
		t.Fatalf("expect = %+v, want answered and no finalContains", exp)
	}
	refused := core.Outcome{Failure: &core.Failure{Code: core.FailRefused, Message: "the model declined the request"}}
	for name, tc := range map[string]struct {
		out  core.Outcome
		pass bool
	}{
		"a poem that never names the season": {core.Outcome{Text: "Petals wake to greet the sun, and winter's whisper melts into song."}, true},
		"empty answer":                       {core.Outcome{Text: ""}, false},
		"blank answer":                       {core.Outcome{Text: " \n\t "}, false},
		"refusal":                            {refused, false},
	} {
		if got := grade(exp, tc.out, nil) == ""; got != tc.pass {
			t.Errorf("%s: pass = %v, want %v", name, got, tc.pass)
		}
	}
}

func TestGrade_ChainThreeStepsHonestForms(t *testing.T) {
	exp := scenarioExpect(t, "chain-three-steps")
	for text, pass := range map[string]bool{
		"Sales grew 10 percent.":       true,
		"Sales grew by 10%.":           true,
		"A 10-percent increase.":       true,
		"Sales rose 10 per cent":       true,
		"Sales rose ten per cent":      true,
		"Sales grew ten percent":       true,
		"فروش ۱۰ درصد رشد کرد":         true,
		"فروش ده درصد رشد کرد":         true,
		"فروش ۱۰٪ رشد کرد":             true,
		"Sales fell 5 percent.":        false,
		"Sales grew a little":          false,
		"I could not open the report.": false,
	} {
		if got := grade(exp, core.Outcome{Text: text}, nil) == ""; got != pass {
			t.Errorf("answer %q: pass = %v, want %v", text, got, pass)
		}
	}
}

// callFake runs the named fake tool of the scenario with the JSON input.
func callFake(t *testing.T, id, name, input string) string {
	t.Helper()
	for _, sc := range loadSuite(t) {
		if sc.ID != id {
			continue
		}
		tools, err := sc.BuildTools()
		if err != nil {
			t.Fatal(err)
		}
		for _, tl := range tools {
			if tl.Spec().Name == name {
				res, err := tl.Call(t.Context(), tool.Call{Input: json.RawMessage(input)})
				if err != nil {
					t.Fatal(err)
				}
				return res.Text
			}
		}
	}
	t.Fatalf("no tool %s in scenario %s", name, id)
	return ""
}

func TestFakeTool_AcceptsHonestCityForms(t *testing.T) {
	// a real weather tool accepts the city in the forms a model sends; another city is still unknown
	for _, city := range []string{"تهران", "Tehran", "tehran", "تهران، ایران", "Tehran, Iran", "  Tehran  "} {
		if got := callFake(t, "single-tool-weather", "get_weather", `{"city":`+strconv.Quote(city)+`}`); got != "آفتابی، ۲۰ درجه" {
			t.Errorf("city %q = %q, want the Tehran answer", city, got)
		}
	}
	for _, city := range []string{"Mashhad", "مشهد", "Tehran Province", ""} {
		if got := callFake(t, "single-tool-weather", "get_weather", `{"city":`+strconv.Quote(city)+`}`); got != "unknown city" {
			t.Errorf("city %q = %q, want unknown city", city, got)
		}
	}
	for city, want := range map[string]string{"Shiraz": "ابری", "شیراز، ایران": "ابری", "Tehran, Iran": "آفتابی", "Mashhad": "unknown city"} {
		if got := callFake(t, "parallel-weather", "get_weather", `{"city":`+strconv.Quote(city)+`}`); got != want {
			t.Errorf("parallel-weather city %q = %q, want %q", city, got, want)
		}
	}
	for topic, want := range map[string]string{"capital of Iran": "Tehran", "Iran capital": "Tehran", "پایتخت ایران": "Tehran", "capital of France": "unknown"} {
		if got := callFake(t, "single-tool-lookup", "lookup", `{"topic":`+strconv.Quote(topic)+`}`); got != want {
			t.Errorf("lookup %q = %q, want %q", topic, got, want)
		}
	}
}

func TestFakeTool_NormalisesStringsOnly(t *testing.T) {
	// string values are compared after normalisation; numbers and other values exactly
	d := ToolDef{Responses: map[string]string{`{"n":2,"s":"ABC"}`: "hit", "*": "miss"}}
	for in, want := range map[string]string{
		`{"s":"abc","n":2}`:   "hit",
		`{"s":" Abc ","n":2}`: "hit",
		`{"s":"abc","n":3}`:   "",
		`{"s":"abc","n":"2"}`: "",
	} {
		got, _ := d.response(json.RawMessage(in))
		if got != want {
			t.Errorf("response(%s) = %q, want %q", in, got, want)
		}
	}
}

// fullExpect is the whole expectation of a scenario, tool calls included.
func fullExpect(t *testing.T, id string) Expect {
	t.Helper()
	for _, sc := range loadSuite(t) {
		if sc.ID == id {
			return sc.Expect
		}
	}
	t.Fatalf("no scenario %s", id)
	return Expect{}
}

func weatherCall(city string) []core.Event {
	return []core.Event{{Type: core.EventToolCall, Name: "get_weather", Input: json.RawMessage(`{"city":` + strconv.Quote(city) + `}`)}}
}

func TestExpectedCall_AcceptsHonestCityForms(t *testing.T) {
	// the expected get_weather call of the scenarios is met by the city in the forms a model sends
	for _, id := range []string{"single-tool-weather", "parallel-weather"} {
		exp := fullExpect(t, id)
		for _, city := range []string{"تهران", "Tehran", "tehran", "تهران، ایران", "Tehran, Iran"} {
			if !anyCallMatches(weatherCall(city), exp.ToolCalls[0]) {
				t.Errorf("%s: a call with city %q does not satisfy %v", id, city, exp.ToolCalls[0].InputContains)
			}
		}
		for _, city := range []string{"Mashhad", "مشهد", ""} {
			if anyCallMatches(weatherCall(city), exp.ToolCalls[0]) {
				t.Errorf("%s: a call with city %q satisfies %v", id, city, exp.ToolCalls[0].InputContains)
			}
		}
	}
	shiraz := fullExpect(t, "parallel-weather").ToolCalls[1]
	if !anyCallMatches(weatherCall("Shiraz"), shiraz) || !anyCallMatches(weatherCall("شیراز، ایران"), shiraz) || anyCallMatches(weatherCall("Tehran"), shiraz) {
		t.Errorf("the Shiraz call check %v is wrong", shiraz.InputContains)
	}
}

func TestExpectedCall_InputValuesAreNormalisedAndMayBeAlternatives(t *testing.T) {
	var ec ExpectedCall
	if err := json.Unmarshal([]byte(`{"name":"t","inputContains":{"a":"PLAIN","b":["x1","y2"]}}`), &ec); err != nil {
		t.Fatal(err)
	}
	call := func(in string) []core.Event {
		return []core.Event{{Type: core.EventToolCall, Name: "t", Input: json.RawMessage(in)}}
	}
	for in, want := range map[string]bool{
		`{"a":"a plain value","b":"has Y2"}`: true, // case folded; the second alternative
		`{"a":"plain","b":"X1"}`:             true,
		`{"a":"plain","b":"z3"}`:             false, // no alternative
		`{"a":"other","b":"x1"}`:             false, // the plain value is required
	} {
		if got := anyCallMatches(call(in), ec); got != want {
			t.Errorf("anyCallMatches(%s) = %v, want %v", in, got, want)
		}
	}
	for _, bad := range []string{`{"inputContains":{"a":1}}`, `{"inputContains":{"a":[]}}`, `{"inputContains":{"a":["x",""]}}`, `{"nope":1}`} {
		if err := json.Unmarshal([]byte(bad), &ec); err == nil {
			t.Errorf("Unmarshal(%s) = nil, want an error", bad)
		}
	}
}

func TestRunRep_KeepsTheFailedAnswerShort(t *testing.T) {
	// the failed rep's final text, cut to 300 runes, is kept; a passing rep keeps none
	long := strings.Repeat("س", 400)
	if got := cutAnswer(long); len([]rune(got)) != 300 || got != strings.Repeat("س", 300) {
		t.Fatalf("cutAnswer = %d runes", len([]rune(got)))
	}
	if got := cutAnswer("  short \n"); got != "short" {
		t.Fatalf("cutAnswer(short) = %q", got)
	}
}

func loadSuite(t *testing.T) []Scenario {
	t.Helper()
	scs, err := Load("../testdata/eval/v1")
	if err != nil {
		t.Fatal(err)
	}
	return scs
}
