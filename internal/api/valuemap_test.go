package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/beevik/etree"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValueMappingCopyContent_MergesEntries(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "src")
	tgtDir := filepath.Join(tmpDir, "tgt")

	require.NoError(t, os.MkdirAll(filepath.Join(srcDir, "META-INF"), os.ModePerm))
	require.NoError(t, os.MkdirAll(filepath.Join(tgtDir, "META-INF"), os.ModePerm))
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "META-INF", "MANIFEST.MF"), []byte("new-manifest"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tgtDir, "META-INF", "MANIFEST.MF"), []byte("old-manifest"), 0o644))

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry><entry><agency>SFSF</agency><schema>RecordType</schema><value>PersonalData</value></entry></group><group id="g2"><entry><agency>A</agency><schema>B</schema><value>C</value></entry></group></vm>`
	targetXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry></group></vm>`
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "value_mapping.xml"), []byte(sourceXML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tgtDir, "value_mapping.xml"), []byte(targetXML), 0o644))

	vm := &ValueMapping{}
	err := vm.CopyContent(srcDir, tgtDir)
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tgtDir, "value_mapping.xml"))
	require.NoError(t, err)

	doc := etree.NewDocument()
	require.NoError(t, doc.ReadFromBytes(content))

	groups := doc.FindElements("/vm/group")
	require.Len(t, groups, 2)

	groupOneEntries := groups[0].FindElements("./entry")
	groupTwoEntries := groups[1].FindElements("./entry")
	assert.Len(t, groupOneEntries, 2)
	assert.Len(t, groupTwoEntries, 1)
}

func TestValueMappingCopyContent_CopiesWhenTargetMissing(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "src")
	tgtDir := filepath.Join(tmpDir, "tgt")

	require.NoError(t, os.MkdirAll(filepath.Join(srcDir, "META-INF"), os.ModePerm))
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "META-INF", "MANIFEST.MF"), []byte("manifest"), 0o644))

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry></group></vm>`
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "value_mapping.xml"), []byte(sourceXML), 0o644))

	vm := &ValueMapping{}
	err := vm.CopyContent(srcDir, tgtDir)
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tgtDir, "value_mapping.xml"))
	require.NoError(t, err)
	assert.Equal(t, sourceXML, string(content))
}

func TestValueMappingHasNewEntries_NoDiffWhenTargetHasExtraLegacyEntries(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "src")
	tgtDir := filepath.Join(tmpDir, "tgt")

	require.NoError(t, os.MkdirAll(srcDir, os.ModePerm))
	require.NoError(t, os.MkdirAll(tgtDir, os.ModePerm))

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry></group></vm>`
	targetXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry><entry><agency>LEGACY</agency><schema>Old</schema><value>X</value></entry></group></vm>`
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "value_mapping.xml"), []byte(sourceXML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tgtDir, "value_mapping.xml"), []byte(targetXML), 0o644))

	differ, err := valueMappingHasNewEntries(filepath.Join(srcDir, "value_mapping.xml"), filepath.Join(tgtDir, "value_mapping.xml"), nil)
	require.NoError(t, err)
	assert.False(t, differ)
}

func TestValueMappingHasNewEntries_DiffWhenSourceHasNewEntries(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "src")
	tgtDir := filepath.Join(tmpDir, "tgt")

	require.NoError(t, os.MkdirAll(srcDir, os.ModePerm))
	require.NoError(t, os.MkdirAll(tgtDir, os.ModePerm))

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry><entry><agency>SFSF</agency><schema>RecordType</schema><value>PersonalData</value></entry></group></vm>`
	targetXML := `<vm version="2.0"><group id="g1"><entry><agency>ERP</agency><schema>InfoType</schema><value>P0000</value></entry></group></vm>`
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "value_mapping.xml"), []byte(sourceXML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tgtDir, "value_mapping.xml"), []byte(targetXML), 0o644))

	differ, err := valueMappingHasNewEntries(filepath.Join(srcDir, "value_mapping.xml"), filepath.Join(tgtDir, "value_mapping.xml"), nil)
	require.NoError(t, err)
	assert.True(t, differ)
}

func TestValueMappingHasNewEntries_SkipsConfiguredSchema(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "src")
	tgtDir := filepath.Join(tmpDir, "tgt")

	require.NoError(t, os.MkdirAll(srcDir, os.ModePerm))
	require.NoError(t, os.MkdirAll(tgtDir, os.ModePerm))

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>FnRBE_ACC</agency><schema>TargetID</schema><value>A</value></entry><entry><agency>SAPCPI</agency><schema>TargetIntegrationProcess</schema><value>B</value></entry></group></vm>`
	targetXML := `<vm version="2.0"></vm>`
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "value_mapping.xml"), []byte(sourceXML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tgtDir, "value_mapping.xml"), []byte(targetXML), 0o644))

	skipSchemas := map[string]bool{"FnRBE_ACC|TargetID|SAPCPI|TargetIntegrationProcess": true}
	differ, err := valueMappingHasNewEntries(filepath.Join(srcDir, "value_mapping.xml"), filepath.Join(tgtDir, "value_mapping.xml"), skipSchemas)
	require.NoError(t, err)
	assert.False(t, differ)
}

func TestMergeValueMappingXML_SkipsConfiguredSchema(t *testing.T) {
	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "src.xml")
	tgt := filepath.Join(tmpDir, "tgt.xml")

	sourceXML := `<vm version="2.0"><group id="g1"><entry><agency>FnRBE_ACC</agency><schema>TargetID</schema><value>A</value></entry><entry><agency>SAPCPI</agency><schema>TargetIntegrationProcess</schema><value>B</value></entry></group><group id="g2"><entry><agency>X</agency><schema>Y</schema><value>1</value></entry><entry><agency>M</agency><schema>N</schema><value>2</value></entry></group></vm>`
	targetXML := `<vm version="2.0"></vm>`
	require.NoError(t, os.WriteFile(src, []byte(sourceXML), 0o644))
	require.NoError(t, os.WriteFile(tgt, []byte(targetXML), 0o644))

	skipSchemas := map[string]bool{"FnRBE_ACC|TargetID|SAPCPI|TargetIntegrationProcess": true}
	require.NoError(t, mergeValueMappingXML(src, tgt, skipSchemas))

	content, err := os.ReadFile(tgt)
	require.NoError(t, err)

	doc := etree.NewDocument()
	require.NoError(t, doc.ReadFromBytes(content))
	groups := doc.FindElements("/vm/group")
	require.Len(t, groups, 1)
	assert.Equal(t, "g2", groups[0].SelectAttrValue("id", ""))
}
