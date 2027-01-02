package secretscan

import "testing"

func TestInFile(t *testing.T) {
	for _, c := range []struct {
		name, text string
		n          int
	}{
		{"src/main/resources/parameters.prop", "#password=x1234567\nERP_URL=https\\://erp.example.com\nERP_Password=geheim123\nERP_Credential=ERP_User\n", 1},
		{"src/main/resources/parameters.prop", "URL=https\\://erp.example.com/a?token\\=abc123def456\n", 1},
		{"src/main/resources/script/a.groovy", "def x = 1\ndef password = \"Geheim123!x\"\n", 1},
		{"src/main/resources/xsd/a.xsd", "<xs:element name=\"password\"/>", 0},
		{"a.pem", "-----BEGIN PRIVATE KEY-----\nabc", 1},
	} {
		got := InFile(c.name, c.text)
		if len(got) != c.n {
			t.Errorf("%s %q: %+v", c.name, c.text, got)
		}
		if n := NewInFile(c.name, c.text, c.text+"\n"); len(n) != 0 && c.name != "a.pem" {
			t.Errorf("%s: not new: %+v", c.name, n)
		}
	}
}
