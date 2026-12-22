package configfile

import (
	"bytes"
	"cmp"
	"regexp"
	"slices"

	"github.com/tailscale/hujson"
)

// configAST is a hujson syntax tree that represents a devbox.json
// configuration. An AST allows the CLI to modify specific parts of a user's
// devbox.json instead of overwriting the entire file. This is important
// because a devbox.json can have user comments that must be preserved when
// saving changes.
//
//   - Unmarshalling is still done with encoding/json.
//   - Marshalling is done by calling configAST.root.Pack to encode the AST as
//     hujson/JWCC. Therefore, any changes to a Config struct will NOT
//     automatically be marshaled back to JSON. Support for modifying a part of
//     the JSON must be explicitly implemented in configAST.
//   - Validation with the AST is complex, so it doesn't do any. It will happily
//     append duplicate object keys and panic on invalid types. The higher-level
//     Config type is responsible for tracking state and making valid edits to
//     the AST.
//
// Be aware that there are 4 ways of representing a package in devbox.json that
// the AST needs to handle:
//
//  1. ["name"] or ["name@version"] (versioned name array)
//  2. {"name": "version"} (packages object member with version string)
//  3. {"name": {"version": "1.2.3"}} (packages object member with package object)
//  4. {"github:F1bonacc1/process-compose/v0.40.2": {}} (packages object member with flakeref)
type configAST struct {
	root hujson.Value
}

// parseConfig parses the bytes of a devbox.json and returns a syntax tree.
func parseConfig(b []byte) (*configAST, error) {
	root, err := hujson.Parse(b)
	if err != nil {
		return nil, err
	}
	return &configAST{root: root}, nil
}

// packagesField gets the "packages" field, initializing it if necessary. The
// member value will either be an array of strings or an object. When it's an
// object, the keys will always be package names and the values will be a
// string or another object. Examples are:
//
//   - {"packages": ["go", "hello"]}
//   - {"packages": {"go": "1.20", "hello: {"platforms": ["aarch64-darwin"]}}}
//
// When migrate is true, the packages value will be migrated from the legacy
// array format to the object format. For example, the array:
//
//	["go@latest", "hello"]
//
// will become:
//
//	{
//		"go": "latest",
//		"hello": ""
//	}
func (c *configAST) packagesField(migrate bool) *hujson.ObjectMember {
	rootObject := c.root.Value.(*hujson.Object)
	i := c.memberIndex(rootObject, "packages")
	if i != -1 {
		switch rootObject.Members[i].Value.Value.Kind() {
		case '[':
			if migrate {
				c.migratePackagesArray(&rootObject.Members[i].Value)
				c.root.Format()
			}
		case 'n':
			// Initialize a null packages field to an empty object.
			rootObject.Members[i].Value.Value = &hujson.Object{
				AfterExtra: []byte{'\n'},
			}
			c.root.Format()
		}
		return &rootObject.Members[i]
	}

	// Add a packages field to the root config object and initialize it with
	// an empty object.
	rootObject.Members = append(rootObject.Members, hujson.ObjectMember{
		Name: hujson.Value{
			Value:       hujson.String("packages"),
			BeforeExtra: []byte{'\n'},
		},
		Value: hujson.Value{Value: &hujson.Object{}},
	})
	c.root.Format()
	return &rootObject.Members[len(rootObject.Members)-1]
}

// appendPackage appends a package to the packages field.
func (c *configAST) appendPackage(name, version string) {
	pkgs := c.packagesField(false)
	switch val := pkgs.Value.Value.(type) {
	case *hujson.Object:
		c.appendPackageToObject(val, name, version)
	case *hujson.Array:
		c.appendPackageToArray(val, joinNameVersion(name, version))
	default:
		panic("packages field must be an object or array")
	}

	// Ensure the packages field is on its own line.
	if !slices.Contains(pkgs.Name.BeforeExtra, '\n') {
		pkgs.Name.BeforeExtra = append(pkgs.Name.BeforeExtra, '\n')
	}
	c.root.Format()
}

func (c *configAST) appendPackageToObject(pkgs *hujson.Object, name, version string) {
	i := c.memberIndex(pkgs, name)
	if i != -1 {
		return
	}

	// Add a new member to the packages object with the package name and
	// version.
	pkgs.Members = append(pkgs.Members, hujson.ObjectMember{
		Name:  hujson.Value{Value: hujson.String(name), BeforeExtra: []byte{'\n'}},
		Value: hujson.Value{Value: hujson.String(version)},
	})
}

func (c *configAST) appendPackageToArray(arr *hujson.Array, versionedName string) {
	var extra []byte
	if len(arr.Elements) > 0 {
		// Put each element on its own line if there
		// will be more than 1.
		extra = []byte{'\n'}
	}
	arr.Elements = append(arr.Elements, hujson.Value{
		BeforeExtra: extra,
		Value:       hujson.String(versionedName),
	})
}

// removePackage removes a package from the packages field.
func (c *configAST) removePackage(name, version string) {
	switch val := c.packagesField(false).Value.Value.(type) {
	case *hujson.Object:
		c.removePackageMember(val, name)
	case *hujson.Array:
		c.removePackageElement(val, name, version)
	default:
		panic("packages field must be an object or array")
	}
	c.root.Format()
}

func (c *configAST) removePackageMember(pkgs *hujson.Object, name string) {
	i := c.memberIndex(pkgs, name)
	if i == -1 {
		return
	}
	pkgs.Members = slices.Delete(pkgs.Members, i, i+1)
}

func (c *configAST) removePackageElement(arr *hujson.Array, name, version string) {
	i := c.packageElementIndex(arr, name, version)
	if i == -1 {
		return
	}
	arr.Elements = slices.Delete(arr.Elements, i, i+1)
}

// setPackageBool sets a bool field on a package.
func (c *configAST) setPackageBool(name, fieldName string, val bool) {
	pkgObject := c.findPkgObject(name)
	if pkgObject == nil {
		return
	}
	if i := c.memberIndex(pkgObject, fieldName); i == -1 {
		pkgObject.Members = append(pkgObject.Members, hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String(fieldName),
				BeforeExtra: []byte{'\n'},
			},
			Value: hujson.Value{Value: hujson.Bool(val)},
		})
	} else {
		pkgObject.Members[i].Value.Value = hujson.Bool(val)
	}

	c.root.Format()
}

func (c *configAST) appendPlatforms(name, fieldName string, platforms []string) {
	if len(platforms) == 0 {
		return
	}

	c.appendStringSliceField(name, fieldName, platforms)
}

func (c *configAST) appendOutputs(name, fieldName string, outputs []string) {
	if len(outputs) == 0 {
		return
	}

	c.appendStringSliceField(name, fieldName, outputs)
}

func (c *configAST) appendAllowInsecure(name, fieldName string, whitelist []string) {
	if len(whitelist) == 0 {
		return
	}

	c.appendStringSliceField(name, fieldName, whitelist)
}

// removePatch removes the patch field and the deprecated patch_glibc field
// from the named package.
func (c *configAST) removePatch(name string) {
	pkgs := c.packagesField(false)
	obj, ok := pkgs.Value.Value.(*hujson.Object)
	if !ok {
		// Packages field is an array.
		return
	}
	i := c.memberIndex(obj, name)
	if i == -1 {
		// Package not found.
		return
	}

	obj, ok = obj.Members[i].Value.Value.(*hujson.Object)
	if !ok {
		// Package is a string, not an object.
		return
	}
	n := len(obj.Members)
	obj.Members = slices.DeleteFunc(obj.Members, func(m hujson.ObjectMember) bool {
		field := m.Name.Value.(hujson.Literal).String()
		return field == "patch" || field == "patch_glibc" // patch_glibc is deprecated
	})
	if len(obj.Members) == n {
		// Neither field exists.
		return
	}
	c.root.Format()
}

// setPatch sets the patch field of the named package.
func (c *configAST) setPatch(name string, mode PatchMode) {
	pkgObject := c.findPkgObject(name)
	if pkgObject == nil {
		return
	}

	glibcIndex := c.memberIndex(pkgObject, "patch_glibc") // deprecated
	patchIndex := c.memberIndex(pkgObject, "patch")
	switch {
	// Neither patch_glibc or patch exist - append a new field.
	case patchIndex == -1 && glibcIndex == -1:
		pkgObject.Members = append(pkgObject.Members, hujson.ObjectMember{
			Name: hujson.Value{
				BeforeExtra: []byte{'\n'},
			},
		})
		patchIndex = len(pkgObject.Members) - 1
		defer c.root.Format()
	// patch_glibc exists and patch doesn't - rename patch_glibc to
	// preserve formatting/comments.
	case patchIndex == -1 && glibcIndex != -1:
		patchIndex = glibcIndex
	// Both patch_glibc and patch exist - delete patch_glibc.
	case patchIndex != -1 && glibcIndex != -1:
		pkgObject.Members = slices.Delete(pkgObject.Members, glibcIndex, glibcIndex+1)
		if patchIndex > glibcIndex {
			patchIndex--
		}
		defer c.root.Format()
	}

	pkgObject.Members[patchIndex].Name.Value = hujson.String("patch")
	pkgObject.Members[patchIndex].Value.Value = hujson.String(string(mode))
}

func (c *configAST) findPkgObject(name string) *hujson.Object {
	pkgs := c.packagesField(true).Value.Value.(*hujson.Object)
	i := c.memberIndex(pkgs, name)
	if i == -1 {
		return nil
	}

	// We need to ensure that the package value is a full object
	// (not a version string) before we can set a custom field on it.
	c.convertVersionToObject(&pkgs.Members[i].Value)

	pkgObject := pkgs.Members[i].Value.Value.(*hujson.Object)
	return pkgObject
}

// migratePackagesArray migrates a legacy array of package versionedNames to an
// object. See packagesField for details.
func (c *configAST) migratePackagesArray(pkgs *hujson.Value) {
	arr := pkgs.Value.(*hujson.Array)
	obj := &hujson.Object{Members: make([]hujson.ObjectMember, len(arr.Elements))}
	for i, elem := range arr.Elements {
		name, version := parseVersionedName(elem.Value.(hujson.Literal).String())

		// Preserve any comments above the array elements.
		var before []byte
		if comment := bytes.TrimSpace(elem.BeforeExtra); len(comment) > 0 {
			before = append([]byte{'\n'}, comment...)
		}
		before = append(before, '\n')

		obj.Members[i] = hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String(name),
				BeforeExtra: before,
			},
			Value: hujson.Value{Value: hujson.String(version)},
		}
	}
	pkgs.Value = obj
}

// convertVersionToObject transforms a version string into an object with the
// version as a field.
func (c *configAST) convertVersionToObject(pkg *hujson.Value) {
	if pkg.Value.Kind() == '{' {
		return
	}

	obj := &hujson.Object{}
	if version, ok := pkg.Value.(hujson.Literal); ok && version.String() != "" {
		obj.Members = append(obj.Members, hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String("version"),
				BeforeExtra: []byte{'\n'},
			},
			Value: hujson.Value{Value: version},
		})
	}
	pkg.Value = obj
}

// memberIndex returns the index of an object member.
func (*configAST) memberIndex(obj *hujson.Object, name string) int {
	return slices.IndexFunc(obj.Members, func(m hujson.ObjectMember) bool {
		return m.Name.Value.(hujson.Literal).String() == name
	})
}

// packageElementIndex returns the index of a package from an array of
// versionedName strings. Both the name and version must match, since the
// array may contain the same package at different versions.
func (*configAST) packageElementIndex(arr *hujson.Array, name, version string) int {
	return slices.IndexFunc(arr.Elements, func(v hujson.Value) bool {
		elemName, elemVersion := parseVersionedName(v.Value.(hujson.Literal).String())
		return elemName == name && elemVersion == version
	})
}

func joinNameVersion(name, version string) string {
	if version == "" {
		return name
	}
	return name + "@" + version
}

func (c *configAST) appendStringSliceField(name, fieldName string, fieldValues []string) {
	pkgObject := c.findPkgObject(name)
	if pkgObject == nil {
		return
	}

	var arr *hujson.Array
	if i := c.memberIndex(pkgObject, fieldName); i == -1 {
		arr = &hujson.Array{
			Elements: make([]hujson.Value, 0, len(fieldValues)),
		}
		pkgObject.Members = append(pkgObject.Members, hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String(fieldName),
				BeforeExtra: []byte{'\n'},
			},
			Value: hujson.Value{Value: arr},
		})
	} else {
		arr = pkgObject.Members[i].Value.Value.(*hujson.Array)
		arr.Elements = slices.Grow(arr.Elements, len(fieldValues))
	}

	for _, p := range fieldValues {
		arr.Elements = append(arr.Elements, hujson.Value{Value: hujson.String(p)})
	}
	c.root.Format()
}

// objectKeysInOrder walks the AST to the object at the given path and returns
// its member names in the order they appear in the file. It returns nil if the
// path doesn't resolve to an object (for example, when the field is missing).
func (c *configAST) objectKeysInOrder(path ...string) []string {
	elem := c.root
	for _, key := range path {
		obj, ok := elem.Value.(*hujson.Object)
		if !ok {
			return nil
		}
		i := c.memberIndex(obj, key)
		if i == -1 {
			return nil
		}
		elem = obj.Members[i].Value
	}

	obj, ok := elem.Value.(*hujson.Object)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(obj.Members))
	for i := range obj.Members {
		names = append(names, obj.Members[i].Name.Value.(hujson.Literal).String())
	}
	return names
}

func (c *configAST) beforeComment(path ...any) []byte {
	elem := c.root
	for _, pathItem := range path {
		obj := elem.Value.(*hujson.Object)
		i, ok := pathItem.(int)
		if !ok {
			i = c.memberIndex(obj, pathItem.(string))
		}
		if i == -1 {
			return nil
		}
		elem = obj.Members[i].Value
	}

	// Match all single are multi line comments.
	re := regexp.MustCompile(`(?:\/\/(.*?)\n)|(?s:\/\*(.*?)\*\/)`)

	return bytes.TrimSpace(
		re.ReplaceAllFunc(elem.BeforeExtra, func(s []byte) []byte {
			singleLineRe := regexp.MustCompile(`\/\/(.*?)\n`)
			multiLineRe := regexp.MustCompile(`(?s:\/\*(.*?)\*\/)`)

			if singleLineRe.Match(s) {
				return singleLineRe.ReplaceAll(s, []byte("$1\n"))
			} else if multiLineRe.Match(s) {
				return multiLineRe.ReplaceAll(s, []byte("$1"))
			}
			return s
		}),
	)
}

func (c *configAST) createMemberIfMissing(key string) *hujson.ObjectMember {
	i := c.memberIndex(c.root.Value.(*hujson.Object), key)
	if i == -1 {
		c.root.Value.(*hujson.Object).Members = append(c.root.Value.(*hujson.Object).Members, hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String(key),
				BeforeExtra: []byte{'\n'},
			},
		})
		i = len(c.root.Value.(*hujson.Object).Members) - 1
	}
	return &c.root.Value.(*hujson.Object).Members[i]
}

func mapToObjectMembers(env map[string]string) []hujson.ObjectMember {
	members := make([]hujson.ObjectMember, 0, len(env))
	for k, v := range env {
		members = append(members, hujson.ObjectMember{
			Name: hujson.Value{
				Value:       hujson.String(k),
				BeforeExtra: []byte{'\n'},
			},
			Value: hujson.Value{Value: hujson.String(v)},
		})
	}
	// Make the order deterministic so we don't keep moving fields around.
	slices.SortFunc(members, func(a, b hujson.ObjectMember) int {
		return cmp.Compare(a.Name.Value.(hujson.Literal).String(), b.Name.Value.(hujson.Literal).String())
	})
	return members
}

func (c *configAST) setEnv(env map[string]string) {
	c.createMemberIfMissing("env").Value.Value = &hujson.Object{
		Members: mapToObjectMembers(env),
	}
	c.root.Format()
}

// migrateShellToTopLevel moves the deprecated "shell.init_hook" and
// "shell.scripts" members up to the root object and removes the "shell" object.
// Comments and formatting are preserved. Scalar fields (init_hook) that already
// exist at the top level take precedence and are not overwritten. For the
// "scripts" object, legacy scripts are merged into the existing top-level
// "scripts" object per name, with top-level entries winning on conflicts. This
// mirrors ConfigFile.Scripts()/MigrateShell().
func (c *configAST) migrateShellToTopLevel() {
	rootObj := c.root.Value.(*hujson.Object)
	shellIdx := c.memberIndex(rootObj, "shell")
	if shellIdx == -1 {
		return
	}

	// Capture any comment attached to the "shell" member itself so it isn't
	// dropped when the member is deleted below. It is transferred to the first
	// field that ends up holding migrated content.
	shellComment := slices.Clone(rootObj.Members[shellIdx].Name.BeforeExtra)
	transferShellComment := func(member *hujson.ObjectMember) {
		if !bytes.Contains(shellComment, []byte("//")) &&
			!bytes.Contains(shellComment, []byte("/*")) {
			return
		}
		member.Name.BeforeExtra = append(shellComment, member.Name.BeforeExtra...)
		shellComment = nil
	}

	shellObj, ok := rootObj.Members[shellIdx].Value.Value.(*hujson.Object)
	if !ok {
		// "shell" isn't an object (e.g. null); just remove it.
		rootObj.Members = slices.Delete(rootObj.Members, shellIdx, shellIdx+1)
		c.root.Format()
		return
	}

	for _, key := range []string{"init_hook", "scripts"} {
		srcIdx := c.memberIndex(shellObj, key)
		if srcIdx == -1 {
			continue
		}
		if dstIdx := c.memberIndex(rootObj, key); dstIdx != -1 {
			// A field with this name already exists at the top level. For the
			// "scripts" object, merge in any legacy scripts whose names aren't
			// already present (top-level entries win). Other fields (init_hook)
			// keep their existing top-level value.
			if key == "scripts" {
				if dstObj, ok := rootObj.Members[dstIdx].Value.Value.(*hujson.Object); ok {
					if srcObj, ok := shellObj.Members[srcIdx].Value.Value.(*hujson.Object); ok {
						c.mergeScriptMembers(dstObj, srcObj)
					}
				}
			}
			transferShellComment(&rootObj.Members[dstIdx])
			continue
		}
		member := shellObj.Members[srcIdx]
		// Ensure the migrated field starts on its own line.
		if !slices.Contains(member.Name.BeforeExtra, '\n') {
			member.Name.BeforeExtra = append([]byte{'\n'}, member.Name.BeforeExtra...)
		}
		transferShellComment(&member)
		rootObj.Members = append(rootObj.Members, member)
	}

	// Remove the now-migrated "shell" object.
	shellIdx = c.memberIndex(rootObj, "shell")
	rootObj.Members = slices.Delete(rootObj.Members, shellIdx, shellIdx+1)
	c.root.Format()
}

// mergeScriptMembers copies script members from src into dst whenever a script
// with the same name doesn't already exist in dst. Existing dst entries take
// precedence, matching ConfigFile.Scripts()/MigrateShell().
func (c *configAST) mergeScriptMembers(dst, src *hujson.Object) {
	for i := range src.Members {
		name := src.Members[i].Name.Value.(hujson.Literal).String()
		if c.memberIndex(dst, name) != -1 {
			continue
		}
		member := src.Members[i]
		// Ensure the merged script starts on its own line.
		if !slices.Contains(member.Name.BeforeExtra, '\n') {
			member.Name.BeforeExtra = append([]byte{'\n'}, member.Name.BeforeExtra...)
		}
		dst.Members = append(dst.Members, member)
	}
}
