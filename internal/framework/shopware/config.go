package shopware

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// ConfigField is a setting a config.xml declares, as SystemConfigService
// reads it: Key is the whole key, such as `SwagPayPal.config.clientId` for a
// plugin's or `core.basicInformation.email` for core's. Type is an
// <input-field>'s type ("text" when it gives none) or a <component>'s name,
// such as "sw-entity-single-select". Label is the English label, and
// Default the <defaultValue> as written. URI and Range are the field's
// <name>.
type ConfigField struct {
	Key       string
	Type      string
	Component bool
	Label     string
	Default   string
	URI       string
	Range     textpos.Range
}

// ConfigKeys knows the settings the config.xml files of a Shopware project
// declare: each plugin's Resources/config/config.xml, read as
// `<Plugin>.config.<name>`, and core's System/Resources/config/<domain>.xml,
// read as `core.<domain>.<name>`. They are read once, when first asked
// for, and kept until FilesChanged reports a change that can alter them.
type ConfigKeys struct {
	rootPath string
	set      atomic.Pointer[func() configSet]
	// read is the last set read, so a change to one of its files can be
	// told from a change to an unrelated XML file.
	read atomic.Pointer[configSet]
}

type configSet struct {
	keys  []string // sorted
	byKey map[string]*ConfigField
	files map[string]bool // clean paths of the files read
}

func NewConfigKeys(rootPath string) *ConfigKeys {
	c := &ConfigKeys{rootPath: rootPath}
	c.Invalidate()
	return c
}

// Invalidate forgets the settings read, after the installed packages
// changed.
func (c *ConfigKeys) Invalidate() {
	if c == nil {
		return
	}
	c.read.Store(nil)
	load := sync.OnceValue(func() configSet {
		set := readConfigSet(c.rootPath)
		c.read.Store(&set)
		return set
	})
	c.set.Store(&load)
}

// FilesChanged forgets the settings read when one of paths, created,
// changed or deleted, is a file they were read from, a plugin's
// config.xml, or a composer.json, which can add or remove a plugin.
func (c *ConfigKeys) FilesChanged(paths []string) {
	if c == nil {
		return
	}
	read := c.read.Load()
	for _, path := range paths {
		path = filepath.Clean(path)
		base := filepath.Base(path)
		if base == pluginConfigFile || base == composerFile || read != nil && read.files[path] ||
			strings.HasSuffix(base, ".xml") && isCoreConfigDir(c.rootPath, filepath.Dir(path)) {
			c.Invalidate()
			return
		}
	}
}

func (c *ConfigKeys) loaded() configSet {
	return (*c.set.Load())()
}

// Matching returns the settings whose key starts with prefix, sorted by
// key. The fields are shared: don't modify them.
func (c *ConfigKeys) Matching(prefix string) []*ConfigField {
	if c == nil {
		return nil
	}
	set := c.loaded()
	var matches []*ConfigField
	for i := sort.SearchStrings(set.keys, prefix); i < len(set.keys) && strings.HasPrefix(set.keys[i], prefix); i++ {
		matches = append(matches, set.byKey[set.keys[i]])
	}
	return matches
}

// Find returns the setting whose key is key, or nil. The field is shared:
// don't modify it.
func (c *ConfigKeys) Find(key string) *ConfigField {
	if c == nil || key == "" {
		return nil
	}
	return c.loaded().byKey[key]
}

func readConfigSet(root string) configSet {
	set := configSet{byKey: make(map[string]*ConfigField), files: make(map[string]bool)}
	for _, src := range configSources(root) {
		fields, ok := readConfigFile(src.path, src.prefix)
		if !ok {
			continue
		}
		set.files[filepath.Clean(src.path)] = true
		for _, f := range fields {
			// The first source that declares a key wins: a shop's own
			// plugins come before the ones installed in vendor/.
			if _, seen := set.byKey[f.Key]; seen {
				continue
			}
			set.byKey[f.Key] = f
			set.keys = append(set.keys, f.Key)
		}
	}
	sort.Strings(set.keys)
	return set
}

// systemConfigService is the service that reads and writes settings by key.
const systemConfigService = `Shopware\Core\System\SystemConfig\SystemConfigService`

// configKeyMethods are SystemConfigService's methods whose first argument,
// $key, is a setting's key.
var configKeyMethods = []string{"get", "getString", "getInt", "getFloat", "getBool", "set", "delete"}

// ConfigKeyContext is a string argument that names a setting: Key is the
// whole string and Partial the part of it before the cursor.
type ConfigKeyContext struct {
	Key     string
	Partial string
}

// ConfigKeyArg recognizes the key argument of SystemConfigService's get(),
// getString(), getInt(), getFloat(), getBool(), set() and delete(), passed
// first or by name as `key:`. receiverType tells the receiver's type; a
// receiver whose type it can't tell, or that is no SystemConfigService, is
// not taken for one.
func ConfigKeyArg(index *symbols.Index, arg ast.CallArg, receiverType func(ast.Expr) string) (*ConfigKeyContext, bool) {
	if arg.InArray || arg.Attribute || arg.Value != ast.ArgString || arg.Receiver == nil || arg.Static || receiverType == nil {
		return nil, false
	}
	if !(arg.Index == 0 && arg.Name == "" || arg.Name == "key") || !isConfigKeyMethod(arg.Method) {
		return nil, false
	}
	fqn := strings.TrimPrefix(receiverType(arg.Receiver), `\`)
	if fqn == "" || fqn != systemConfigService && (index == nil || !index.IsSubtypeOf(fqn, systemConfigService)) {
		return nil, false
	}
	return &ConfigKeyContext{Key: arg.Text, Partial: arg.Partial}, true
}

func isConfigKeyMethod(method string) bool {
	for _, m := range configKeyMethods {
		if strings.EqualFold(m, method) {
			return true
		}
	}
	return false
}
