package live

import (
	"strings"
	"testing"
)

// The values are invented. Split so that key scanners do not take them for real ones.
func TestSecretsFound(t *testing.T) {
	s := open(t, private(t))
	for _, tc := range []struct{ text, secret string }{
		{"use AKIA" + "Q7XPL2M9ZR4TV6WB here", "AKIA" + "Q7XPL2M9ZR4TV6WB"},
		{"glpat-" + "Zk38fJq02LmXcVb71TnR", "glpat-" + "Zk38fJq02LmXcVb71TnR"},
		{"PGPASSWORD=Lamp-Cedar psql", "Lamp-Cedar"},
		{"signing_key: Zk38fJq02LmXcVb71TnR", "Zk38fJq02LmXcVb71TnR"},
		{"SLACK_TOKEN=lamp4821cedar", "lamp4821cedar"},
		{"run it --password Lamp-Cedar-77 now", "Lamp-Cedar-77"},
		{`password := "Lamp-Cedar-77"`, "Lamp-Cedar-77"},
		{`if password == "Lamp-Cedar-77" {`, "Lamp-Cedar-77"},
		{`{:password => "Lamp-Cedar-77"}`, "Lamp-Cedar-77"},
		{`const password: string = "Lamp-Cedar-77";`, "Lamp-Cedar-77"},
		{"<db><password>Lamp-Cedar-77</password></db>", "Lamp-Cedar-77"},
		{"machine x login zq password Lamp-Cedar-77", "Lamp-Cedar-77"},
		{"ENV DB_PASSWORD Lamp-Cedar-77", "Lamp-Cedar-77"},
		{`secret = b"Lamp-Cedar-77"`, "Lamp-Cedar-77"},
		{"redis://:Lamp77Cedar@host:6379", "Lamp77Cedar"},
		{"curl -s -u admin:Lamp-Cedar-77 https://x.example", "Lamp-Cedar-77"},
		{"mysql -uroot -pLampCedar77 shop", "LampCedar77"},
		{"The password for the wifi is Lamp-Cedar-77.", "Lamp-Cedar-77"},
		{"Bearer q8ZtR2mLx7VbN4kWc9Yd", "q8ZtR2mLx7VbN4kWc9Yd"},
		{"passphrase: lamp cedar seven", "lamp cedar seven"},
		{"-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEpAIBAAKC\nZelda+Q2xLmT7v\n-----END RSA PRIVATE KEY-----\nbye", "MIIEpAIBAAKC\nZelda+Q2xLmT7v"},
		{"é -----BEGIN " + "PRIVATE KEY-----\nMIIEpAIBAAKC\ncut off", "MIIEpAIBAAKC\ncut off"},
	} {
		var got []string
		for _, sp := range ask(t, s, request{Op: "find", Text: tc.text}).Spans {
			if sp.Category == "KEY" && sp.Why != whyCode {
				got = append(got, string([]rune(tc.text)[sp.Start:sp.End]))
			}
		}
		if len(got) != 1 || got[0] != tc.secret {
			t.Errorf("%q: got %q", tc.text, got)
		}
	}
}

func TestCodeInAPasswordPlaceIsMarked(t *testing.T) {
	s := open(t, private(t))
	for _, text := range []string{"  password: string;", "secret = process.env.APP_SECRET;", "token = getToken({ req });", "Login is broken.",
		"password: str = None", "secret := loc[2]", "it is a password: it must not be put back", "password: { type: String }", "login: async (form) => {", "password = os.environ[\"X\"]"} {
		r := ask(t, s, request{Op: "find", Text: text})
		if len(r.Spans) == 0 || r.Spans[0].Category != "KEY" || r.Spans[0].Why != whyCode {
			t.Errorf("%q: %+v", text, r.Spans)
		}
	}
	for _, text := range []string{"password is sunshine", `password = "string"`, "password: Tr0ub4dor"} {
		if r := ask(t, s, request{Op: "find", Text: text}); len(r.Spans) == 0 || r.Spans[0].Why == whyCode {
			t.Errorf("%q: %+v", text, r.Spans)
		}
	}
	for _, text := range []string{`import x from "@types/node"`, "@staticmethod", "CACHE_KEY=users", "The password for the wifi is wrong again", "the bearer of this letter", "mysql -p shop", "curl -u admin https://x.example", "class sk-some-css-class-name"} {
		for _, sp := range ask(t, s, request{Op: "find", Text: text}).Spans {
			if sp.Category == "KEY" || sp.Category == "USERNAME" {
				t.Errorf("%q: %+v", text, sp)
			}
		}
	}
}

// A password listed as an ordinary value first must not come back as one.
func TestAListedPasswordIsAKey(t *testing.T) {
	s := open(t, private(t))
	ask(t, s, request{Op: "swap", Text: "Lamp-Cedar-77", Spans: []Span{{Start: 0, End: 13, Category: "VALUE"}}})
	text := "password: Lamp-Cedar-77"
	r := ask(t, s, request{Op: "find", Text: text})
	if len(r.Spans) != 1 || r.Spans[0].Category != "KEY" || r.Spans[0].Standin != "" {
		t.Fatalf("%+v", r.Spans)
	}
	ask(t, s, request{Op: "swap", Text: text, Spans: []Span{{Start: 10, End: 23, Category: "KEY"}}})
	if r := ask(t, s, request{Op: "find", Text: "try Lamp-Cedar-77"}); len(r.Spans) != 1 || r.Spans[0].Category != "KEY" {
		t.Fatalf("bare: %+v", r.Spans)
	}
}

func TestRestoreOnlyWhatWasGiven(t *testing.T) {
	s := open(t, private(t))
	text := "Zelda Quorn, Bolat Pim"
	ask(t, s, request{Op: "swap", Text: text, Spans: []Span{at(text, "Zelda Quorn", 0, "PERSON"), at(text, "Bolat Pim", 0, "PERSON")}})
	r := ask(t, s, request{Op: "restore", Text: "[PERSON_1] [PERSON_2]", Only: &[]string{"[PERSON_2]"}})
	if *r.Text != "[PERSON_1] Bolat Pim" || strings.Join(r.Left, "") != "[PERSON_1]" {
		t.Fatalf("%+v %q", r, *r.Text)
	}
	if r := ask(t, s, request{Op: "restore", Text: "[PERSON_1]", Only: &[]string{}}); *r.Text != "[PERSON_1]" {
		t.Fatal("an empty list must put back nothing")
	}
	web := "<script>[PERSON_1]</script> https://bad.example/[PERSON_2]"
	if r := ask(t, s, request{Op: "restore", Text: web}); r.Error == "" {
		t.Fatal("web-page code must still be refused")
	}
	if r := ask(t, s, request{Op: "restore", Text: web, Plain: true}); r.Error != "" || *r.Text != "<script>Zelda Quorn</script> https://bad.example/Bolat Pim" {
		t.Fatalf("plain: %+v", r)
	}
	held := ask(t, s, request{Op: "restore", Text: web, Plain: true, Only: &[]string{"[PERSON_1]"}})
	if strings.Join(held.Left, "") != "[PERSON_2]" {
		t.Fatalf("plain must say what it left: %+v", held)
	}
}
