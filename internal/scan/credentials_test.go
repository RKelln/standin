package scan

import (
	"strings"
	"testing"

	"github.com/RKelln/standin/internal/mapping"
)

func TestCredentialValues(t *testing.T) {
	for _, tc := range []struct{ input, secret string }{
		{`SERVICE_API_KEY=made-up-key-4821`, "made-up-key-4821"},
		{`export SERVICE_API_KEY="made up key 4821"`, "made up key 4821"},
		{`{"password":"invented\\\"pass-4821","status":"ok"}`, `invented\\\"pass-4821`},
		{`{\"api_key\":\"invented-key-4821\"}`, "invented-key-4821"},
		{`{\"password\":\"a\\\"tail-4821\"}`, `a\\\"tail-4821`},
		{`{\"password\":\"tail-4821\\\\\"}`, `tail-4821\\\\`},
		{`password=red,blue`, "red,blue"},
		{`{"client_secret":"invented-key-4821"}`, "invented-key-4821"},
		{`access_token = 'invented-key-4821'`, "invented-key-4821"},
		{`refresh_token: invented-key-4821`, "invented-key-4821"},
		{`auth_token: invented-key-4821`, "invented-key-4821"},
		{`Authorization: Bearer invented-key-4821`, "invented-key-4821"},
		{`{"Authorization":"Basic aW52ZW50ZWQ6cGFzcw=="}`, "aW52ZW50ZWQ6cGFzcw=="},
		{`postgres://invented:made-up-pass-4821@localhost/db`, "made-up-pass-4821"},
		{`postgres://user:password=abc,tail@localhost/db`, "password=abc,tail"},
		{`password="fake.person@example.invalid+tail-4821"`, "fake.person@example.invalid+tail-4821"},
		{`password="4111 1111 1111 1111 extra"`, "4111 1111 1111 1111 extra"},
		{`password is invented-pass-4821`, "invented-pass-4821"},
		{`password="false"`, "false"},
		{`password=false`, "false"},
		{`password=null`, "null"},
		{`api_key="api_key"`, "api_key"},
		{`password="$actual-pass-4821"`, "$actual-pass-4821"},
		{`password="%actual-pass-4821"`, "%actual-pass-4821"},
		{`password="<actual-pass-4821>"`, "<actual-pass-4821>"},
		{`password="[actual-pass-4821]"`, "[actual-pass-4821]"},
		{`password="invented-pass-4821`, "invented-pass-4821"},
		{`password=\"invented-pass-4821`, "invented-pass-4821"},
		{"password=\"invented-pass-4821\nnext line stays", "invented-pass-4821"},
		{"password=\\\"invented-pass-4821\r\nnext line stays", "invented-pass-4821"},
		{`password=\"invented-pass-4821\`, `invented-pass-4821\`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			m := mapping.New()
			got, n := Replace(tc.input, nil, m)
			at := strings.LastIndex(tc.input, tc.secret)
			want := tc.input[:at] + "[VALUE_1]" + tc.input[at+len(tc.secret):]
			if got != want || n != 1 {
				t.Fatalf("got %q (%d matches), want %q", got, n, want)
			}
			if e, ok := m.FindValue(tc.secret); !ok || e.Standin != "[VALUE_1]" {
				t.Fatal("the complete value must be mapped for restore and later bare detection")
			}
		})
	}
}

func TestCredentialNonValues(t *testing.T) {
	for _, in := range []string{
		`cache_key=users`, `next_page_token=cursor`, `monkey=banana`, `password_count=7`,
		`SERVICE_API_KEY=$SERVICE_API_KEY`, `password="${DB_PASSWORD}"`, `token=$(get-token)`,
		`password=%DB_PASSWORD%`, `password=<value>`, `api_key=[VALUE]`,
		`api_key=api_key`, `password=[VALUE_1]`, `Authorization: Bearer $API_TOKEN`,
		`--password <value>`, `use --password to set the value`,
		`https://example.invalid/path`,
	} {
		if hits := credentialHits(in); len(hits) != 0 {
			t.Errorf("%q: unexpected credential hits %+v", in, hits)
		}
	}
}

func TestCredentialKnownOverlap(t *testing.T) {
	for _, tc := range []struct{ in, known, whole string }{
		{`password="fake.person@example.invalid+tail-4821"`, "fake.person@example.invalid", "fake.person@example.invalid+tail-4821"},
		{`password="prefix-4821-fake.person@example.invalid"`, "fake.person@example.invalid", "prefix-4821-fake.person@example.invalid"},
		{`note password=secret-4821 trailing`, "note password=secret", "note password=secret-4821"},
		{`password=secret-4821 trailing note`, "4821 trailing note", "secret-4821 trailing note"},
	} {
		m := mapping.New()
		m.Get("EMAIL", tc.known)
		k := NewKnown(m)
		got, _ := Replace(tc.in, k, m)
		if got != strings.Replace(tc.in, tc.whole, "[VALUE_1]", 1) {
			t.Fatalf("partial overlap left data visible: %q", got)
		}
		if len(k.Find(tc.in)) != 1 {
			t.Fatal("known finding needed by hook warnings was lost")
		}
		if e, ok := m.FindValue(tc.whole); !ok || e.Value() != tc.whole {
			t.Fatal("whole match not mapped for exact restore")
		}
	}
}
