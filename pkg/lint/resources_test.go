package lint

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBrokenResource(t *testing.T) {
	root := t.TempDir()
	tFlow{pkg: "P", id: "Flow", steps: []tStep{tScript("S1", "Log", "Log.groovy")}, scripts: map[string]string{"Log.groovy": "def x = 1\n"}}.write(t, root)
	const xsl = `<xsl:stylesheet version="1.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`
	for name, text := range map[string]string{
		"mapping/good.xsl":       xsl + `</xsl:stylesheet>`,
		"mapping/open.xsl":       xsl + `<xsl:template match="/"></xsl:stylesheet>`,
		"mapping/other.xslt":     `<order/>`,
		"mapping/result.xsl":     `<order xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xsl:version="1.0"/>`,
		"mapping/entity.xsl":     `<!DOCTYPE a [<!ENTITY nl "&#xa;">]>` + xsl + `&nl;</xsl:stylesheet>`,
		"mapping/latin.xsl":      "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>" + xsl + "\xe4</xsl:stylesheet>",
		"xsd/order.xsd":          `<schema/>`,
		"wsdl/service.wsdl":      `<definitions>`,
		"json/bom.json":          "\ufeff{}",
		"json/order.json":        `{"a": 1,}`,
		"mapping/graphical.mmap": `not looked at`,
	} {
		p := filepath.Join(root, "P", "Flow", "src/main/resources", name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
	res, err := Run(context.Background(), Options{Dir: root})
	require.NoError(t, err)
	var got []string
	for _, f := range findingsOf(res, "broken-resource", "Flow") {
		assert.Equal(t, SevError, f.Severity)
		got = append(got, filepath.Base(f.File))
	}
	assert.ElementsMatch(t, []string{"open.xsl", "other.xslt", "order.xsd", "service.wsdl", "order.json"}, got)
}
