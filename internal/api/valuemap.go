package api

import (
	"bufio"
	"fmt"
	"net/textproto"
	"os"
	"strings"

	"github.com/beevik/etree"
	"github.com/engswee/flashpipe/internal/file"
	"github.com/engswee/flashpipe/internal/httpclnt"
	"github.com/rs/zerolog/log"
)

type ValueMapping struct {
	exe *httpclnt.HTTPExecuter
	typ string
}

type valueMappingRow struct {
	SrcAgency string
	SrcSchema string
	SrcValue  string
	TgtAgency string
	TgtSchema string
	TgtValue  string
}

// NewIntegration returns an initialised Integration instance.
func NewValueMapping(exe *httpclnt.HTTPExecuter) DesigntimeArtifact {
	i := new(ValueMapping)
	i.exe = exe
	i.typ = "ValueMapping"
	return i
}

func (vm *ValueMapping) Create(id string, name string, packageId string, artifactDir string) error {
	return create(id, name, packageId, artifactDir, vm.typ, vm.exe)
}
func (vm *ValueMapping) Update(id string, name string, packageId string, artifactDir string) error {
	log.Info().Msgf("Update of Value Mapping %v by executing delete followed by create", id)
	err := deleteCall(id, vm.typ, vm.exe)
	if err != nil {
		return err
	}
	return create(id, name, packageId, artifactDir, vm.typ, vm.exe)
}
func (vm *ValueMapping) Deploy(id string) error {
	return deploy(id, vm.typ, vm.exe)
}
func (vm *ValueMapping) Delete(id string) error {
	return deleteCall(id, vm.typ, vm.exe)
}
func (vm *ValueMapping) Get(id string, version string) (string, string, bool, error) {
	return get(id, version, vm.typ, vm.exe)
}
func (vm *ValueMapping) Download(targetFile string, id string) error {
	return download(targetFile, id, vm.typ, vm.exe)
}
func (vm *ValueMapping) CopyContent(srcDir string, tgtDir string) error {
	configuredSchemas, err := vm.getConfiguredSchemas(srcDir, tgtDir)
	if err != nil {
		return err
	}

	// Copy META-INF and value_mapping.xml separately so that other directories like QA, STG, PRD not copied
	err = file.ReplaceDir(srcDir+"/META-INF", tgtDir+"/META-INF")
	if err != nil {
		return err
	}
	err = mergeValueMappingXML(srcDir+"/value_mapping.xml", tgtDir+"/value_mapping.xml", configuredSchemas)
	if err != nil {
		return err
	}
	// Copy also metainfo.prop that contains the description if it is available
	if file.Exists(srcDir + "/metainfo.prop") {
		err = file.CopyFile(srcDir+"/metainfo.prop", tgtDir+"/metainfo.prop")
		if err != nil {
			return err
		}
	}
	return nil
}
func (vm *ValueMapping) CompareContent(srcDir string, tgtDir string, _ []string, _ string) (bool, error) {
	configuredSchemas, err := vm.getConfiguredSchemas(srcDir, tgtDir)
	if err != nil {
		return false, err
	}

	// Diff directories
	log.Info().Msg("Checking for changes in META-INF directory")
	metaDiffer := file.DiffDirectories(srcDir+"/META-INF", tgtDir+"/META-INF")
	log.Info().Msg("Checking for changes in value_mapping.xml")
	xmlDiffer, err := valueMappingHasNewEntries(srcDir+"/value_mapping.xml", tgtDir+"/value_mapping.xml", configuredSchemas)
	if err != nil {
		return false, err
	}
	// TODO - The API for value mapping does not return metainfo.prop, so we can't compare it

	return metaDiffer || xmlDiffer, nil
}

func valueMappingHasNewEntries(sourceFile string, targetFile string, skipSchemas map[string]bool) (bool, error) {
	sourceRows, err := parseValueMappingRows(sourceFile, skipSchemas)
	if err != nil {
		return false, err
	}
	if len(sourceRows) == 0 {
		return false, nil
	}
	if !file.Exists(targetFile) {
		return true, nil
	}

	targetRows, err := parseValueMappingRows(targetFile, skipSchemas)
	if err != nil {
		return false, err
	}

	targetCSV := map[string]bool{}
	for _, row := range targetRows {
		targetCSV[row.csvLine()] = true
	}
	for _, row := range sourceRows {
		if !targetCSV[row.csvLine()] {
			return true, nil
		}
	}
	return false, nil
}

func mergeValueMappingXML(sourceFile string, targetFile string, skipSchemas map[string]bool) error {
	sourceDoc := etree.NewDocument()
	err := sourceDoc.ReadFromFile(sourceFile)
	if err != nil {
		return err
	}
	sourceRoot := sourceDoc.SelectElement("vm")
	if sourceRoot == nil {
		return fmt.Errorf("invalid value mapping XML content in %v", sourceFile)
	}

	if !file.Exists(targetFile) {
		if len(skipSchemas) == 0 {
			return file.CopyFile(sourceFile, targetFile)
		}
		filteredDoc := etree.NewDocument()
		filteredRoot := filteredDoc.CreateElement("vm")
		for _, attr := range sourceRoot.Attr {
			filteredRoot.CreateAttr(attr.FullKey(), attr.Value)
		}
		for _, sourceGroup := range sourceRoot.FindElements("./group") {
			if !shouldSkipGroup(sourceGroup, skipSchemas) {
				filteredRoot.AddChild(sourceGroup.Copy())
			}
		}
		return filteredDoc.WriteToFile(targetFile)
	}

	targetDoc := etree.NewDocument()
	err = targetDoc.ReadFromFile(targetFile)
	if err != nil {
		return err
	}
	targetRoot := targetDoc.SelectElement("vm")
	if targetRoot == nil {
		return fmt.Errorf("invalid value mapping XML content in %v or %v", sourceFile, targetFile)
	}

	for _, sourceGroup := range sourceRoot.FindElements("./group") {
		if shouldSkipGroup(sourceGroup, skipSchemas) {
			continue
		}

		groupID := sourceGroup.SelectAttrValue("id", "")
		targetGroup := findGroupByID(targetRoot, groupID)
		if targetGroup == nil {
			targetRoot.AddChild(sourceGroup.Copy())
			continue
		}

		existingEntries := map[string]bool{}
		for _, targetEntry := range targetGroup.FindElements("./entry") {
			existingEntries[entryKey(targetEntry)] = true
		}
		for _, sourceEntry := range sourceGroup.FindElements("./entry") {
			signature := entryKey(sourceEntry)
			if !existingEntries[signature] {
				targetGroup.AddChild(sourceEntry.Copy())
				existingEntries[signature] = true
			}
		}
	}

	return targetDoc.WriteToFile(targetFile)
}

func (vm *ValueMapping) getConfiguredSchemas(srcDir string, tgtDir string) (map[string]bool, error) {
	configured := map[string]bool{}
	if vm.exe == nil {
		return configured, nil
	}

	id, err := getArtifactIDFromManifest(srcDir)
	if err != nil {
		return nil, err
	}
	if id == "" {
		id, err = getArtifactIDFromManifest(tgtDir)
		if err != nil {
			return nil, err
		}
	}
	if id == "" {
		return configured, nil
	}

	urlPath := fmt.Sprintf("/api/v1/ValueMappingDesigntimeArtifacts(Id='%v',Version='active')/ValMapSchema", id)
	resp, err := readOnlyCallWithBodyAndAcceptType(urlPath, nil, "Get Value Mapping schema states", "application/xml", vm.exe)
	if err != nil {
		return nil, err
	}

	respBody, err := vm.exe.ReadRespBody(resp)
	if err != nil {
		return nil, err
	}

	doc := etree.NewDocument()
	err = doc.ReadFromBytes(respBody)
	if err != nil {
		return nil, err
	}

	for _, properties := range findElementsByLocalName(doc.Root(), "properties") {
		values := map[string]string{}
		for _, child := range properties.ChildElements() {
			values[localXMLName(child.Tag)] = strings.TrimSpace(child.Text())
		}
		if strings.EqualFold(values["State"], "Configured") {
			key := schemaKey(values["SrcAgency"], values["SrcId"], values["TgtAgency"], values["TgtId"])
			if key != "" {
				configured[key] = true
			}
		}
	}

	return configured, nil
}

func parseValueMappingRows(filePath string, skipSchemas map[string]bool) ([]valueMappingRow, error) {
	doc := etree.NewDocument()
	err := doc.ReadFromFile(filePath)
	if err != nil {
		return nil, err
	}

	root := doc.SelectElement("vm")
	if root == nil {
		return nil, fmt.Errorf("invalid value mapping XML content in %v", filePath)
	}

	rows := make([]valueMappingRow, 0)
	for _, group := range root.FindElements("./group") {
		entries := group.FindElements("./entry")
		if len(entries) < 2 {
			continue
		}
		src := entries[0]
		tgt := entries[1]
		row := valueMappingRow{
			SrcAgency: entryField(src, "agency"),
			SrcSchema: entryField(src, "schema"),
			SrcValue:  entryField(src, "value"),
			TgtAgency: entryField(tgt, "agency"),
			TgtSchema: entryField(tgt, "schema"),
			TgtValue:  entryField(tgt, "value"),
		}
		if len(skipSchemas) > 0 && skipSchemas[row.schemaKey()] {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func shouldSkipGroup(group *etree.Element, skipSchemas map[string]bool) bool {
	if len(skipSchemas) == 0 {
		return false
	}
	entries := group.FindElements("./entry")
	if len(entries) < 2 {
		return false
	}
	key := schemaKey(entryField(entries[0], "agency"), entryField(entries[0], "schema"), entryField(entries[1], "agency"), entryField(entries[1], "schema"))
	return skipSchemas[key]
}

func getArtifactIDFromManifest(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	manifestPath := dir + "/META-INF/MANIFEST.MF"
	if !file.Exists(manifestPath) {
		return "", nil
	}

	manifestFile, err := os.Open(manifestPath)
	if err != nil {
		return "", err
	}
	defer manifestFile.Close()

	tp := textproto.NewReader(bufio.NewReader(manifestFile))
	headers, err := tp.ReadMIMEHeader()
	if err != nil {
		return "", err
	}
	id := headers.Get("Bundle-SymbolicName")
	id = strings.ReplaceAll(id, " ", "")
	id = strings.ReplaceAll(id, ";singleton:=true", "")
	return id, nil
}

func entryField(entry *etree.Element, name string) string {
	e := entry.SelectElement(name)
	if e == nil {
		return ""
	}
	return strings.TrimSpace(e.Text())
}

func localXMLName(tag string) string {
	if strings.Contains(tag, ":") {
		parts := strings.SplitN(tag, ":", 2)
		return parts[1]
	}
	return tag
}

func findElementsByLocalName(root *etree.Element, localName string) []*etree.Element {
	if root == nil {
		return nil
	}
	results := make([]*etree.Element, 0)
	if localXMLName(root.Tag) == localName {
		results = append(results, root)
	}
	for _, child := range root.ChildElements() {
		results = append(results, findElementsByLocalName(child, localName)...)
	}
	return results
}

func schemaKey(srcAgency string, srcSchema string, tgtAgency string, tgtSchema string) string {
	return strings.TrimSpace(srcAgency) + "|" + strings.TrimSpace(srcSchema) + "|" + strings.TrimSpace(tgtAgency) + "|" + strings.TrimSpace(tgtSchema)
}

func (r valueMappingRow) schemaKey() string {
	return schemaKey(r.SrcAgency, r.SrcSchema, r.TgtAgency, r.TgtSchema)
}

func (r valueMappingRow) csvLine() string {
	return strings.Join([]string{r.SrcAgency, r.SrcSchema, r.SrcValue, r.TgtAgency, r.TgtSchema, r.TgtValue}, ",")
}

func findGroupByID(root *etree.Element, id string) *etree.Element {
	for _, group := range root.FindElements("./group") {
		if group.SelectAttrValue("id", "") == id {
			return group
		}
	}
	return nil
}

func entryKey(entry *etree.Element) string {
	agency := ""
	schema := ""
	value := ""

	if agencyElement := entry.SelectElement("agency"); agencyElement != nil {
		agency = strings.TrimSpace(agencyElement.Text())
	}
	if schemaElement := entry.SelectElement("schema"); schemaElement != nil {
		schema = strings.TrimSpace(schemaElement.Text())
	}
	if valueElement := entry.SelectElement("value"); valueElement != nil {
		value = strings.TrimSpace(valueElement.Text())
	}

	return agency + "|" + schema + "|" + value
}
