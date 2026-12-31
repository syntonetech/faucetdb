package mssql

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// bosDefinition is the part of a Kingdee BOS object definition needed to
// resolve user-facing field names to SQL Server columns.
type bosDefinition struct {
	FormID       string `db:"FID"`
	BaseObjectID string `db:"FBASEOBJECTID"`
	ModelTypeID  int    `db:"FMODELTYPEID"`
	KernelXML    string `db:"KERNELXML"`
}

type bosXMLNode struct {
	Name     string
	Attrs    map[string]string
	Text     string
	Children []*bosXMLNode
}

func decodeBOSXML(r io.Reader) (*bosXMLNode, error) {
	d := xml.NewDecoder(r)
	var stack []*bosXMLNode
	var root *bosXMLNode
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &bosXMLNode{Name: t.Name.Local, Attrs: make(map[string]string)}
			for _, a := range t.Attr {
				if a.Name.Local != "" {
					n.Attrs[a.Name.Local] = a.Value
				}
			}
			if len(stack) == 0 {
				root = n
			} else {
				p := stack[len(stack)-1]
				p.Children = append(p.Children, n)
			}
			stack = append(stack, n)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func (n *bosXMLNode) child(name string) *bosXMLNode {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if strings.EqualFold(c.Name, name) {
			return c
		}
	}
	return nil
}

func (n *bosXMLNode) value() string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(n.Text)
	for _, c := range n.Children {
		b.WriteString(c.value())
	}
	return strings.TrimSpace(b.String())
}

func (n *bosXMLNode) childValue(name string) string { return n.child(name).value() }

func cloneBOSNode(n *bosXMLNode) *bosXMLNode {
	if n == nil {
		return nil
	}
	c := &bosXMLNode{Name: n.Name, Text: n.Text, Attrs: make(map[string]string, len(n.Attrs))}
	for k, v := range n.Attrs {
		c.Attrs[k] = v
	}
	for _, child := range n.Children {
		c.Children = append(c.Children, cloneBOSNode(child))
	}
	return c
}

func childIndex(parent *bosXMLNode, target *bosXMLNode) int {
	for i, c := range parent.Children {
		if c == target {
			return i
		}
	}
	return -1
}

func bosObjectID(n *bosXMLNode) string {
	if n == nil {
		return ""
	}
	if id := n.Attrs["oid"]; id != "" {
		return id
	}
	return n.childValue("Id")
}

func matchBOSNode(candidates []*bosXMLNode, update *bosXMLNode) *bosXMLNode {
	if oid := update.Attrs["oid"]; oid != "" {
		for _, c := range candidates {
			if strings.EqualFold(bosObjectID(c), oid) {
				return c
			}
		}
	}
	if key := update.childValue("Key"); key != "" {
		for _, c := range candidates {
			if strings.EqualFold(c.childValue("Key"), key) &&
				(update.childValue("EntityKey") == "" || strings.EqualFold(c.childValue("EntityKey"), update.childValue("EntityKey"))) {
				return c
			}
		}
	}
	if id := update.childValue("Id"); id != "" {
		for _, c := range candidates {
			if strings.EqualFold(c.childValue("Id"), id) {
				return c
			}
		}
	}
	for _, identity := range []string{"ClassName", "Name", "OrderId", "Suffix", "Caption"} {
		value := update.childValue(identity)
		if value == "" {
			continue
		}
		for _, c := range candidates {
			if strings.EqualFold(c.childValue(identity), value) {
				return c
			}
		}
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	return nil
}

func mergeBOSNode(target, patch *bosXMLNode) {
	for k, v := range patch.Attrs {
		if k != "action" {
			target.Attrs[k] = v
		}
	}
	for _, update := range patch.Children {
		var candidates []*bosXMLNode
		for _, child := range target.Children {
			if child.Name == update.Name {
				candidates = append(candidates, child)
			}
		}
		match := matchBOSNode(candidates, update)
		if strings.EqualFold(update.Attrs["action"], "remove") {
			if i := childIndex(target, match); i >= 0 {
				target.Children = append(target.Children[:i], target.Children[i+1:]...)
			}
			continue
		}
		if match == nil {
			target.Children = append(target.Children, cloneBOSNode(update))
		} else if len(update.Children) > 0 || update.Attrs["oid"] != "" || strings.EqualFold(update.Attrs["action"], "edit") {
			mergeBOSNode(match, update)
		} else if i := childIndex(target, match); i >= 0 {
			target.Children[i] = cloneBOSNode(update)
		}
	}
}

func mergeBOSElements(target, patch *bosXMLNode) {
	for _, update := range patch.Children {
		var candidates []*bosXMLNode
		for _, child := range target.Children {
			if child.Name == update.Name {
				candidates = append(candidates, child)
			}
		}
		match := matchBOSNode(candidates, update)
		if strings.EqualFold(update.Attrs["action"], "remove") {
			if i := childIndex(target, match); i >= 0 {
				target.Children = append(target.Children[:i], target.Children[i+1:]...)
			}
			continue
		}
		if match == nil {
			target.Children = append(target.Children, cloneBOSNode(update))
		} else if strings.EqualFold(update.Attrs["action"], "edit") || update.Attrs["oid"] != "" {
			mergeBOSNode(match, update)
		} else if i := childIndex(target, match); i >= 0 {
			target.Children[i] = cloneBOSNode(update)
		}
	}
}

var bosPhysicalName = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)

func bosEntityTable(entity *bosXMLNode) string {
	var search func(*bosXMLNode) string
	search = func(n *bosXMLNode) string {
		if n == nil {
			return ""
		}
		if (strings.EqualFold(n.Name, "TableName") || strings.EqualFold(n.Name, "PhysicalTableName")) && n.value() != "" {
			return n.value()
		}
		for _, c := range n.Children {
			if v := search(c); v != "" {
				return v
			}
		}
		return ""
	}
	if table := search(entity); table != "" {
		return table
	}
	if table := entity.child("Table"); table != nil {
		if name := table.childValue("Name"); name != "" {
			return name
		}
		if name := table.value(); name != "" {
			return name
		}
	}
	entryName := strings.TrimSpace(entity.childValue("EntryName"))
	if !bosPhysicalName.MatchString(entryName) {
		return ""
	}
	if strings.HasPrefix(strings.ToUpper(entryName), "T_") {
		return entryName
	}
	return "T_" + entryName
}

func bosFieldName(n *bosXMLNode) string {
	return n.childValue("FieldName")
}

func bosFieldDescription(n *bosXMLNode) string {
	name := n.child("Name")
	if name == nil {
		name = n.child("Caption")
	}
	if name == nil {
		return ""
	}
	// BOS localized values often carry a locale key. Prefer Simplified Chinese.
	var chinese string
	var first string
	var walk func(*bosXMLNode)
	walk = func(item *bosXMLNode) {
		if item == nil {
			return
		}
		value := strings.TrimSpace(item.Text)
		if value != "" {
			if first == "" {
				first = value
			}
			if item.Attrs["Key"] == "2052" || item.Attrs["LocaleId"] == "2052" || item.Attrs["LocaleID"] == "2052" {
				chinese = value
			}
		}
		for _, child := range item.Children {
			walk(child)
		}
	}
	walk(name)
	if chinese != "" {
		return chinese
	}
	return name.value()
}

func parseBOSFieldDescriptions(definitions []bosDefinition) map[string]map[string]string {
	byID := make(map[string]bosDefinition, len(definitions))
	for _, definition := range definitions {
		if definition.FormID != "" {
			byID[strings.ToLower(definition.FormID)] = definition
		}
	}
	result := make(map[string]map[string]string)
	ids := make([]string, 0, len(byID))
	for id, definition := range byID {
		if definition.ModelTypeID == 100 || definition.ModelTypeID == 400 {
			ids = append(ids, id)
		}
	}
	depth := func(id string) int {
		count := 0
		seen := map[string]bool{id: true}
		current := byID[id]
		for count < 24 && current.BaseObjectID != "" {
			parentID := strings.ToLower(strings.TrimSpace(current.BaseObjectID))
			parent, ok := byID[parentID]
			if !ok || seen[parentID] {
				break
			}
			seen[parentID] = true
			count++
			current = parent
		}
		return count
	}
	sort.Slice(ids, func(i, j int) bool {
		di, dj := depth(ids[i]), depth(ids[j])
		if di != dj {
			return di < dj
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		leaf := byID[id]
		chain := []bosDefinition{leaf}
		seen := map[string]bool{id: true}
		current := leaf
		for len(chain) < 24 && current.BaseObjectID != "" {
			parentID := strings.ToLower(strings.TrimSpace(current.BaseObjectID))
			parent, ok := byID[parentID]
			if !ok || seen[parentID] {
				break
			}
			seen[parentID] = true
			chain = append(chain, parent)
			current = parent
		}
		var elements *bosXMLNode
		for i := len(chain) - 1; i >= 0; i-- {
			root, err := decodeBOSXML(strings.NewReader(chain[i].KernelXML))
			if err != nil || root == nil {
				continue
			}
			patch := root.child("BusinessInfo")
			patch = patch.child("BusinessInfo")
			patch = patch.child("Elements")
			if patch == nil {
				continue
			}
			if elements == nil {
				elements = cloneBOSNode(patch)
			} else {
				mergeBOSElements(elements, patch)
			}
		}
		if elements == nil {
			continue
		}
		entityTables := make(map[string]string)
		headTable := ""
		for _, entity := range elements.Children {
			if strings.HasSuffix(entity.Name, "Entity") {
				table := bosEntityTable(entity)
				entityTables[strings.ToLower(entity.childValue("Key"))] = table
				if strings.EqualFold(entity.Name, "HeadEntity") {
					headTable = table
				}
			}
		}
		for _, field := range elements.Children {
			if !strings.HasSuffix(field.Name, "Field") {
				continue
			}
			column, description := bosFieldName(field), bosFieldDescription(field)
			if column == "" || description == "" {
				continue
			}
			table := field.childValue("TableName")
			if table == "" {
				entityKey := field.childValue("EntityKey")
				if entityKey == "" {
					table = headTable
				} else {
					table = entityTables[strings.ToLower(entityKey)]
				}
				if table != "" {
					if suffix := strings.TrimLeft(field.childValue("Suffix"), "_"); suffix != "" && !strings.HasSuffix(strings.ToLower(table), "_"+strings.ToLower(suffix)) {
						table += "_" + suffix
					}
				}
			}
			if table == "" {
				continue
			}
			columns := result[strings.ToLower(table)]
			if columns == nil {
				columns = make(map[string]string)
				result[strings.ToLower(table)] = columns
			}
			columns[strings.ToLower(column)] = description
		}
	}
	return result
}

func (c *MSSQLConnector) fetchKingdeeFieldDescriptions(ctx context.Context) (map[string]map[string]string, error) {
	c.metadataMu.Lock()
	defer c.metadataMu.Unlock()
	if c.metadataLoaded {
		return c.fieldDescriptions, nil
	}
	var exists bool
	if err := c.db.GetContext(ctx, &exists, `SELECT CASE WHEN OBJECT_ID(N'dbo.T_META_OBJECTTYPE', N'U') IS NULL THEN 0 ELSE 1 END`); err != nil {
		return nil, err
	}
	if !exists {
		c.metadataLoaded = true
		return nil, nil
	}
	var definitions []bosDefinition
	const query = `WITH BosChain AS (
		SELECT FID, FBASEOBJECTID, FMODELTYPEID, CONVERT(nvarchar(max), FKERNELXML) AS KERNELXML,
			CAST(N'/' + CONVERT(nvarchar(128), FID) + N'/' AS nvarchar(max)) AS ChainPath, 0 AS Depth
		FROM dbo.T_META_OBJECTTYPE
		WHERE FMODELTYPEID IN (100, 400) AND FKERNELXML IS NOT NULL
		UNION ALL
		SELECT parent.FID, parent.FBASEOBJECTID, parent.FMODELTYPEID,
			CONVERT(nvarchar(max), parent.FKERNELXML),
			CAST(chain.ChainPath + CONVERT(nvarchar(128), parent.FID) + N'/' AS nvarchar(max)), chain.Depth + 1
		FROM dbo.T_META_OBJECTTYPE AS parent
		JOIN BosChain AS chain ON chain.FBASEOBJECTID = parent.FID
		WHERE chain.Depth < 23 AND parent.FKERNELXML IS NOT NULL
			AND CHARINDEX(N'/' + CONVERT(nvarchar(128), parent.FID) + N'/', chain.ChainPath) = 0
	)
	SELECT FID, ISNULL(FBASEOBJECTID, '') AS FBASEOBJECTID, FMODELTYPEID, KERNELXML
	FROM (
		SELECT FID, FBASEOBJECTID, FMODELTYPEID, KERNELXML,
			ROW_NUMBER() OVER (PARTITION BY FID ORDER BY Depth) AS RowNumber
		FROM BosChain
	) AS Deduplicated
	WHERE RowNumber = 1
	OPTION (MAXRECURSION 24)`
	if err := c.db.SelectContext(ctx, &definitions, query); err != nil {
		return nil, fmt.Errorf("read Kingdee BOS field metadata: %w", err)
	}
	c.fieldDescriptions = parseBOSFieldDescriptions(definitions)
	c.metadataLoaded = true
	return c.fieldDescriptions, nil
}
