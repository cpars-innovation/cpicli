package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleURI = "ctype::AdapterVariant/cname::sap:Demo/tp::HTTP/mp::None/direction::Receiver/version::1.2.0"

// made up in the shape of the editor's answer
const sampleSchema = `{"helpUrl":"https://example.com/help","navigationTabs":[{"key":"conn","sections":[{"key":"details","rows":[
 {"key":"address","label":"Address","dataType":"xsd:string","isMandatory":true,"isExternalizable":true,"regexConstraint":"Constraint.isValidRegex(https?://.+)","message":"give a URL","condition":{}},
 {"key":"odd","dataType":"xsd:string","regexConstraint":"(?=x)y"},
 {"key":"proxy","label":"Proxy","dataType":"xsd:string","defaultValue":"Internet","comboMetadata":[{"key":"Internet","label":"Internet"},{"key":"On-Premise","label":"On premise"}],
  "childSectionTO":[{"key":"nested","rows":[{"key":"location","label":"Location","dataType":"xsd:string","isMandatory":true,"condition":{"conditionType":"BasicCondition","key":"proxy","valueList":["On-Premise"]}}]}]},
 {"key":"auth","dataType":"xsd:string","defaultValue":"None","comboMetadata":[{"key":"None"},{"key":"Basic"},{"key":"Principal","condition":{"conditionType":"BasicCondition","key":"proxy","valueList":["On-Premise"]}}]},
 {"key":"timeout","dataType":"xsd:integer","defaultValue":60000},
 {"key":"pin","dataType":"xsd:integer","isPassword":true},
 {"key":"retry","dataType":"xsd:boolean","condition":{"conditionType":"NotCondition","complexSubConditions":[{"conditionType":"OrCondition","complexSubConditions":[{"conditionType":"BasicCondition","key":"auth","valueList":["Basic"]},{"conditionType":"BasicCondition","key":"quiet","valueList":["true"]},{"conditionType":"BasicCondition","key":"proxy","valueList":["On-Premise"]}]}]}},
 {"key":"quiet","dataType":"xsd:boolean","defaultValue":"0"},
 {"key":"codes","dataType":"isTable","isMandatory":true,"columnsMetadata":[{"key":"Code","dataType":"xsd:string"}]}]}]}]}`

func TestSchemaCheck(t *testing.T) {
	s, err := ParseSchema(sampleURI, []byte(sampleSchema))
	require.NoError(t, err)
	require.Len(t, s.Fields, 10)
	assert.Equal(t, "60000", s.Field("timeout", nil).Default)
	assert.Equal(t, "Code", s.Field("codes", nil).Columns[0].Key)
	assert.Nil(t, s.Field("nope", nil))
	problems := func(kv ...string) map[string]string {
		v := map[string]string{"address": "https://x.example.com"}
		for i := 0; i < len(kv); i += 2 {
			v[kv[i]] = kv[i+1]
		}
		out := map[string]string{}
		for _, p := range s.Check(v) {
			out[p.Key] = p.Message
		}
		return out
	}
	for _, c := range []struct {
		given []string
		want  map[string]string
	}{
		{nil, map[string]string{}},
		{[]string{"address", ""}, map[string]string{"address": "needs a value"}},
		{[]string{"address", "ftp://x"}, map[string]string{"address": `"ftp://x" is not accepted: give a URL`}},
		{[]string{"address", "{{Host}}", "timeout", "{{T}}", "odd", "x"}, map[string]string{}},
		{[]string{"proxy", "Cloud"}, map[string]string{"proxy": `"Cloud" is not offered; possible: Internet, On-Premise`}},
		{[]string{"proxy", "On-Premise"}, map[string]string{"location": "needs a value"}},
		{[]string{"proxy", "On-Premise", "location", "L1", "auth", "Principal", "retry", "maybe"}, map[string]string{}},
		{[]string{"auth", "Principal"}, map[string]string{"auth": `"Principal" does not go with the other settings; possible: None, Basic`}},
		{[]string{"proxy", "{{P}}", "auth", "Principal"}, map[string]string{}}, // unknown which applies
		{[]string{"timeout", "soon", "retry", "maybe"}, map[string]string{"timeout": `"soon" is not a whole number`, "retry": `"maybe" is neither true nor false`}},
		{[]string{"retry", "0"}, map[string]string{}},
		{[]string{"retry", "maybe", "quiet", "1"}, map[string]string{}}, // 1 is true: retry is hidden
		{[]string{"pin", "geheim"}, map[string]string{"pin": "the value is not a whole number"}},
	} {
		assert.Equal(t, c.want, problems(c.given...), "%v", c.given)
	}
}

func TestParseSchemaRefuses(t *testing.T) {
	for _, text := range []string{"<html>", "{}", `{"navigationTabs":[{"sections":[{"rows":[{"key":"a","condition":{"conditionType":"New"}}]}]}]}`} {
		_, err := ParseSchema(sampleURI, []byte(text))
		assert.Error(t, err, text)
	}
	s, err := ParseSchema(sampleURI, []byte(`{"navigationTabs":[]}`)) // a component without settings
	require.NoError(t, err)
	assert.Empty(t, s.Check(map[string]string{"a": "b"}))
}
