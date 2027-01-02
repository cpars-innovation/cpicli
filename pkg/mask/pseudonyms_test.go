package mask

import (
	"strings"
	"testing"
	"time"
)

func pseudonyms(t *testing.T, c PseudonymConfig) *Pseudonyms {
	t.Helper()
	p, err := NewPseudonyms(c, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPseudonyms(t *testing.T) {
	p := pseudonyms(t, PseudonymConfig{Hosts: true, OwnHost: "acme-dev.integrationsuite.cfapps.eu10.hana.ondemand.com:443", Words: []string{"Globex"}, Fields: []string{"CustomerNumber"},
		Names: map[string][]string{KindFlow: {"Orders_In", "Orders_In_Copy", "Orders in", "R&D in"}, KindPackage: {"Orders"}}})
	for _, c := range []struct{ in, want string }{
		{"to ops@acme.example, cc ops@acme.example and hr@acme.example", "to [EMAIL_1], cc [EMAIL_1] and [EMAIL_2]"},
		{"call +49 151 23456789", "call [PHONE_1]"},
		{"IBAN DE89 3704 0044 0532 0130 00 EUR", "IBAN [IBAN_1] EUR"},
		{"password=ops@acme.example", "password=••••"},
		{"card 4111 1111 1111 1111", "card •••• •••• •••• 1111"},
		{"https://erp.partner.example/sap/bc", "https://[HOST_1]/sap/bc"},
		{"http://erpprd:8000/x and erpprd", "http://[HOST_2]:8000/x and erpprd"},
		{"https://me:pw@erp.partner.example/a", "https://••••:••••@[HOST_1]/a"},
		{"host=sftp.partner.de:22, 10.1.2.3.", "host=[HOST_3]:22, [HOST_4]."},
		{"https://acme-dev.it-cpi018-rt.cfapps.eu10.hana.ondemand.com/http/a", "https://acme-dev.it-cpi018-rt.cfapps.eu10.hana.ondemand.com/http/a"},
		{`xmlns:x="http://www.w3.org/2001/XMLSchema" http://sap.com/xi/XI`, `xmlns:x="http://www.w3.org/2001/XMLSchema" http://sap.com/xi/XI`},
		{"import com.sap.gateway.ip.core.customdev.util.Message; import java.io.*; x.it; message.getBody(java.lang.String)", "import com.sap.gateway.ip.core.customdev.util.Message; import java.io.*; x.it; message.getBody(java.lang.String)"},
		{"script::GroovyScript/version::1.1.2 https://{{Host}}/a ${property.host}", "script::GroovyScript/version::1.1.2 https://{{Host}}/a ${property.host}"},
		{"Orders/Orders_In/Orders_In.iflw, Orders_In_Copy, Orders in, Orders_Int, MyOrders", "[PACKAGE_1]/[FLOW_1]/[FLOW_1].iflw, [FLOW_2], [FLOW_3], Orders_Int, MyOrders"},
		{"GLOBEX_Billing for Globex", "[NAME_1]_Billing for [NAME_2]"},
		{"<a:CustomerNumber x='1'>4711</a:CustomerNumber><Other>4711</Other>", "<a:CustomerNumber x='1'>[VALUE_1]</a:CustomerNumber><Other>4711</Other>"},
		{`"customernumber":"4711"`, `"customernumber":"[VALUE_1]"`},
		{`\"CustomerNumber\":\"4712\"`, `\"CustomerNumber\":\"[VALUE_2]\"`},
		{`{"id":"R\u0026D in","text":"R&D in"}`, `{"id":"[FLOW_4]","text":"[FLOW_5]"}`},
		{`{"name":"CustomerNumber","value":"4711"}`, `{"name":"CustomerNumber","value":"[VALUE_1]"}`},
		{"CustomerNumber=4711", "CustomerNumber=[VALUE_1]"},
	} {
		got := p.Text(c.in)
		if got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
		if again := p.Text(got); again != got {
			t.Errorf("a second time: %s -> %s", got, again)
		}
		if !strings.Contains(got, Dots) && p.Restore(got) != c.in {
			t.Errorf("restored %q, want %q", p.Restore(got), c.in)
		}
	}
	if u := p.Unknown("[EMAIL_1] [EMAIL_99] [EMAIL_99] [1] [OTHER_1]"); len(u) != 1 || u[0] != "[EMAIL_99]" {
		t.Errorf("unknown %v", u)
	}
}

func TestPseudonymsGoOn(t *testing.T) {
	p := pseudonyms(t, PseudonymConfig{})
	p.Text("a@b.example c@d.example")
	known, counters := p.State()
	q, err := NewPseudonyms(PseudonymConfig{}, known[:1], counters)
	if err != nil {
		t.Fatal(err)
	}
	// the value of EMAIL_2 is gone: its number must not get another one
	if got := q.Text("a@b.example c@d.example"); got != "[EMAIL_1] [EMAIL_3]" {
		t.Error(got)
	}
	if got := q.Restore("[EMAIL_1] [EMAIL_2]"); got != "a@b.example [EMAIL_2]" {
		t.Error(got)
	}
	if _, err := NewPseudonyms(PseudonymConfig{Words: []string{"AB"}}, nil, nil); err == nil {
		t.Error("a word of two letters was taken")
	}
	// numbers of JSON identifiers stay, as with dots
	if got := q.Text(`{"messageId":"004917712345678","mail":"a@b.example"}`); !strings.Contains(got, "004917712345678") || !strings.Contains(got, "[EMAIL_1]") {
		t.Error(got)
	}
}

func TestPseudonymsManyNames(t *testing.T) {
	var names []string
	for i := range 3000 {
		names = append(names, "Flow_"+strings.Repeat("x", i%7)+string(rune('A'+i%26))+strings.Repeat("y", i%11))
	}
	p := pseudonyms(t, PseudonymConfig{Hosts: true, Names: map[string][]string{KindFlow: names}})
	start := time.Now()
	p.Text(strings.Repeat("calls Flow_A and https://a.partner.example/x then Flow_None\n", 20000))
	if d := time.Since(start); d > 10*raceSlowdown*time.Second {
		t.Errorf("took %s", d)
	}
}
