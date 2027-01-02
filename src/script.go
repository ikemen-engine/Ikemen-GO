package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
	"gopkg.in/ini.v1"
)

// menuRun returns whether the menu is active and, on close, an optional next screen.
func runMenu(l *lua.LState) (bool, string, error) {
	if err := l.CallByParam(lua.P{Fn: l.GetGlobal("menuRun"), NRet: 2, Protect: true}); err != nil {
		return false, "", err
	}
	active, ok := l.Get(-2).(lua.LBool)
	next, _ := l.Get(-1).(lua.LString)
	l.Pop(2)
	if !ok {
		return false, "", fmt.Errorf("menuRun must return a boolean")
	}
	return bool(active), string(next), nil
}

// Data handlers
func luaRegister(l *lua.LState, name string, f func(*lua.LState) int) {
	l.Register(name, f)
}
func nilArg(l *lua.LState, argi int) bool {
	//if l.GetTop() < argi {
	//	return true
	//}
	lv := l.Get(argi)
	return lua.LVIsFalse(lv) && lv != lua.LFalse
}
func strArg(l *lua.LState, argi int) string {
	if !lua.LVCanConvToString(l.Get(argi)) {
		l.RaiseError("\nArgument %v is not a string: %v\n", argi, l.Get(argi))
	}
	return l.ToString(argi)
}
func numArg(l *lua.LState, argi int) float64 {
	num, ok := l.Get(argi).(lua.LNumber)
	if !ok {
		l.RaiseError("\nArgument %v is not a number: %v\n", argi, l.Get(argi))
	}
	return float64(num)
}
func paletteIndexArg(l *lua.LState, argi int, pl *PaletteList) int {
	pair, ok := l.Get(argi).(*lua.LTable)
	if !ok {
		return pl.SelectablePalIndex(int(numArg(l, argi)))
	}
	// A group and index address the palette directly, bypassing slot mappings
	var key [2]uint16
	for i := range key {
		n, ok := pair.RawGetInt(i + 1).(lua.LNumber)
		if !ok || n != lua.LNumber(uint16(n)) {
			l.ArgError(argi, "expected {group, index} with values from 0 to 65535")
		}
		key[i] = uint16(n)
	}
	idx, ok := pl.PalTable[key]
	if !ok || idx < 0 || idx >= len(pl.palettes) {
		l.ArgError(argi, fmt.Sprintf("palette %d,%d not found", key[0], key[1]))
	}
	return idx
}
func boolArg(l *lua.LState, argi int) bool {
	return l.ToBool(argi)
}
func tableArg(l *lua.LState, argi int) *lua.LTable {
	return l.ToTable(argi)
}
func tableHasKey(t *lua.LTable, key string) bool {
	return t.RawGetString(key) != lua.LNil
}
func newUserData(l *lua.LState, value interface{}) *lua.LUserData {
	ud := l.NewUserData()
	ud.Value = value
	return ud
}
func toUserData(l *lua.LState, argi int) interface{} {
	if ud := l.ToUserData(argi); ud != nil {
		return ud.Value
	}
	return nil
}
func userDataError(l *lua.LState, argi int, udtype interface{}) {
	l.RaiseError("\nArgument %v is not a userdata of type: %T\n", argi, udtype)
}

// Helper: flatten anonymous embedded structs into a parent table while
// preserving Go struct field order.
// Only applies to anonymous embedded fields without explicit `lua`/`ini` tags.
func flattenEmbeddedStructToLuaTable(l *lua.LState, table *lua.LTable, v reflect.Value) {
	if !v.IsValid() {
		return
	}
	// Unwrap pointers.
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		// Skip unexported.
		if field.PkgPath != "" {
			continue
		}
		fv := v.Field(i)
		// Recursively flatten nested anonymous embedded structs with no tags.
		if field.Anonymous &&
			field.Tag.Get("lua") == "" &&
			field.Tag.Get("ini") == "" {
			ft := field.Type
			if ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				flattenEmbeddedStructToLuaTable(l, table, fv)
				continue
			}
		}
		if fv.Kind() == reflect.Ptr && fv.IsNil() {
			continue
		}
		key := field.Tag.Get("lua")
		if key == "" {
			key = field.Tag.Get("ini")
		}
		if key == "" {
			key = field.Name
		}
		// Don't clobber keys already set on the parent table.
		if table.RawGetString(key) != lua.LNil {
			continue
		}
		table.RawSetString(key, toLValue(l, fv.Interface()))
	}
}

func toLValue(l *lua.LState, v interface{}) lua.LValue {
	if v == nil {
		return lua.LNil
	}

	// If this came from encoding/json with Decoder.UseNumber(),
	// treat json.Number precisely: prefer int when possible, else float.
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return lua.LNumber(i)
		}
		if f, err := n.Float64(); err == nil {
			return lua.LNumber(f)
		}
		return lua.LNil
	}

	rv := reflect.ValueOf(v)
	//rt := reflect.TypeOf(v)

	switch val := v.(type) {
	case *Anim, *BGDef, *Fnt, *Sff, *Snd, *TextSprite, *Animation, *PalFX, *Rect, *Fade, *Model:
		// If it's one of our recognized pointer types, store it as userdata.
		ud := l.NewUserData()
		ud.Value = val
		return ud
	case *bgMusic:
		// Expose bgMusic as a plain Lua table
		t := l.NewTable()
		t.RawSetString("bgm", lua.LString(val.bgmusic))
		t.RawSetString("loop", lua.LNumber(val.bgmloop))
		t.RawSetString("volume", lua.LNumber(val.bgmvolume))
		t.RawSetString("loopstart", lua.LNumber(val.bgmloopstart))
		t.RawSetString("loopend", lua.LNumber(val.bgmloopend))
		t.RawSetString("startposition", lua.LNumber(val.bgmstartposition))
		t.RawSetString("freqmul", lua.LNumber(val.bgmfreqmul))
		t.RawSetString("loopcount", lua.LNumber(val.bgmloopcount))
		return t
	}

	// If pointer but not recognized:
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return lua.LNil
		}
		rv = rv.Elem() // Dereference
	}

	// Handle by reflected kind:
	switch rv.Kind() {
	case reflect.Struct:
		table := l.NewTable()
		t := rv.Type()
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)

			// Skip unexported.
			if field.PkgPath != "" {
				continue
			}

			fieldValue := rv.Field(i)

			// If this is an anonymous embedded struct (or *struct) with no explicit
			// lua/ini tag, flatten its fields into the parent table in declaration order.
			if field.Anonymous &&
				field.Tag.Get("lua") == "" &&
				field.Tag.Get("ini") == "" {

				ft := field.Type
				if ft.Kind() == reflect.Ptr {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					flattenEmbeddedStructToLuaTable(l, table, fieldValue)
					continue
				}
			}

			// Skip nil pointers.
			if fieldValue.Kind() == reflect.Ptr && fieldValue.IsNil() {
				continue
			}

			// Special case: pattern-mapped maps (ini:"map:...") with an EMPTY lua tag should flatten
			// their entriesdirectly into the parent Lua table instead of creating a nested subtable.
			if fieldValue.Kind() == reflect.Map {
				iniTag := field.Tag.Get("ini")
				luaTag := field.Tag.Get("lua")
				if luaTag == "" && strings.HasPrefix(strings.ToLower(iniTag), "map:") &&
					fieldValue.Type().Key().Kind() == reflect.String {

					keys := fieldValue.MapKeys()
					strKeys := make([]string, 0, len(keys))
					for _, k := range keys {
						strKeys = append(strKeys, k.String())
					}
					sort.Strings(strKeys)
					for _, sk := range strKeys {
						v := fieldValue.MapIndex(reflect.ValueOf(sk))
						table.RawSetString(sk, toLValue(l, v.Interface()))
					}
					continue
				}
			}

			// Use 'lua' tag as the key, fall back to 'ini' tag, then field name.
			key := field.Tag.Get("lua")
			if key == "" {
				key = field.Tag.Get("ini")
			}
			if key == "" {
				key = field.Name
			}

			// Recursively convert field value.
			table.RawSetString(key, toLValue(l, fieldValue.Interface()))
		}
		return table

	case reflect.Map:
		table := l.NewTable()
		// Preserve numeric keys as numeric Lua keys
		keyKind := rv.Type().Key().Kind()
		keys := rv.MapKeys()

		switch keyKind {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			ikeys := make([]int64, 0, len(keys))
			valuesByKey := make(map[int64]reflect.Value, len(keys))
			for _, k := range keys {
				iv := k.Int()
				ikeys = append(ikeys, iv)
				valuesByKey[iv] = rv.MapIndex(k)
			}
			sort.Slice(ikeys, func(i, j int) bool { return ikeys[i] < ikeys[j] })
			for _, iv := range ikeys {
				table.RawSet(lua.LNumber(iv), toLValue(l, valuesByKey[iv].Interface()))
			}
			return table

		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			ukeys := make([]uint64, 0, len(keys))
			valuesByKey := make(map[uint64]reflect.Value, len(keys))
			for _, k := range keys {
				uv := k.Uint()
				ukeys = append(ukeys, uv)
				valuesByKey[uv] = rv.MapIndex(k)
			}
			sort.Slice(ukeys, func(i, j int) bool { return ukeys[i] < ukeys[j] })
			for _, uv := range ukeys {
				table.RawSet(lua.LNumber(uv), toLValue(l, valuesByKey[uv].Interface()))
			}
			return table
		}

		// Fallback: deterministic order via stringified keys
		strKeys := make([]string, 0, len(keys))
		valuesByKey := make(map[string]reflect.Value, len(keys))
		for _, k := range keys {
			sk := fmt.Sprintf("%v", k.Interface())
			strKeys = append(strKeys, sk)
			valuesByKey[sk] = rv.MapIndex(k)
		}
		sort.Strings(strKeys)
		for _, sk := range strKeys {
			table.RawSetString(sk, toLValue(l, valuesByKey[sk].Interface()))
		}
		return table

	case reflect.Array, reflect.Slice:
		table := l.NewTable()
		for i := 0; i < rv.Len(); i++ {
			table.Append(toLValue(l, rv.Index(i).Interface()))
		}
		return table

	case reflect.String:
		return lua.LString(rv.String())

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return lua.LNumber(rv.Int())

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return lua.LNumber(rv.Uint())

	case reflect.Float32, reflect.Float64:
		return lua.LNumber(RoundFloat(rv.Float(), 6))

	case reflect.Bool:
		if rv.Bool() {
			return lua.LTrue
			//return lua.LNumber(int(1))
		}
		return lua.LFalse
		//return lua.LNumber(int(0))

	default:
		// Fallback for unsupported types
		return lua.LString(fmt.Sprintf("%v", rv.Interface()))
	}
}

func luaIniAppendOrder(l *lua.LState, tbl *lua.LTable, key string) {
	if tbl == nil || strings.HasPrefix(key, "__") {
		return
	}
	order, _ := tbl.RawGetString("__order").(*lua.LTable)
	if order == nil {
		order = l.NewTable()
		tbl.RawSetString("__order", order)
	}
	for i := 1; i <= order.Len(); i++ {
		if order.RawGetInt(i).String() == key {
			return
		}
	}
	order.Append(lua.LString(key))
}

func setNestedLuaKey(l *lua.LState, tbl *lua.LTable, key string, val lua.LValue, keepMeta bool) {
	parts := strings.Split(key, ".")
	cur := tbl
	for i, part := range parts {
		if keepMeta {
			luaIniAppendOrder(l, cur, part)
		}
		if i == len(parts)-1 {
			// Last segment: set the value. If this key was already promoted to a
			// table by a child key, keep the scalar value as table metadata.
			if keepMeta {
				if subTbl, ok := cur.RawGetString(part).(*lua.LTable); ok {
					subTbl.RawSetString("__value", val)
					return
				}
			}
			cur.RawSetString(part, val)
			return
		}
		// Intermediate segment: ensure there's a table here. If a previous scalar
		// value existed for the same key, preserve it as __value.
		existing := cur.RawGetString(part)
		if subTbl, ok := existing.(*lua.LTable); ok {
			cur = subTbl
		} else {
			newTbl := l.NewTable()
			if keepMeta && existing != lua.LNil {
				newTbl.RawSetString("__value", existing)
			}
			cur.RawSetString(part, newTbl)
			cur = newTbl
		}
	}
}

// Lowercases section names and replaces spaces with underscores.
func normalizeSectionName(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return name
	}
	// Collapse any whitespace runs (spaces/tabs/etc.) into single underscores.
	return strings.Join(strings.Fields(name), "_")
}

// Splits a comma-separated INI value into tokens, but only on commas that are not inside single or double quotes.
func splitIniListOutsideQuotes(s string) []string {
	var out []string
	var b strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	flush := func() {
		tok := strings.TrimSpace(b.String())
		b.Reset()
		if tok != "" {
			out = append(out, tok)
		}
	}
	for _, r := range s {
		if escaped {
			// Keep escaped char as-is; escape handling is mainly to avoid incorrectly toggling quote state on \" or \'.
			b.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && (inSingle || inDouble) {
			escaped = true
			b.WriteRune(r)
			continue
		}
		switch r {
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
			b.WriteRune(r)
			continue
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
			b.WriteRune(r)
			continue
		case ',':
			if !inSingle && !inDouble {
				flush()
				continue
			}
			b.WriteRune(r)
			continue
		default:
			b.WriteRune(r)
		}
	}
	flush()
	// If we didn't actually split (i.e. no top-level commas), return the original value as a single token so callers can treat it as scalar.
	trimmed := strings.TrimSpace(s)
	if len(out) == 0 {
		if trimmed == "" {
			return nil
		}
		return []string{trimmed}
	}
	if len(out) == 1 && out[0] == trimmed {
		return []string{trimmed}
	}
	return out
}

// Converts an INI value string into a typed Lua value
func parseIniLuaValue(l *lua.LState, raw string) lua.LValue {
	s := strings.TrimSpace(raw)
	if s == "" {
		// Empty stays as empty string (matches typical INI semantics)
		return lua.LString("")
	}
	// 1) Comma-separated list (split only on commas OUTSIDE quotes) -> Lua array table
	parts := splitIniListOutsideQuotes(s)
	if len(parts) > 1 {
		tbl := l.NewTable()
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			tbl.Append(parseIniLuaValue(l, p))
		}
		return tbl
	}
	// 2) Quoted string wins over bool/number when it's a single scalar token
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		if unq, err := strconv.Unquote(s); err == nil {
			return lua.LString(unq)
		}
		// Fallback: strip outer quotes if Unquote fails
		return lua.LString(s[1 : len(s)-1])
	}
	// 3) Bool
	switch strings.ToLower(s) {
	case "true":
		return lua.LTrue
	case "false":
		return lua.LFalse
	}
	// 4) Number (prefer int, else float)
	if i, err := strconv.ParseInt(s, 0, 64); err == nil {
		return lua.LNumber(i)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return lua.LNumber(RoundFloat(f, 6))
	}
	// Defensive fallback (should be rare)
	return lua.LString(s)
}

func iniToLuaTable(l *lua.LState, f *ini.File, normalizeSections bool, keepMeta bool) *lua.LTable {
	t := l.NewTable()
	if f == nil {
		return t
	}
	for _, sec := range f.Sections() {
		secTable := l.NewTable()
		for _, k := range sec.Keys() {
			name := k.Name()
			val := parseIniLuaValue(l, k.Value())
			if strings.Contains(name, ".") {
				// use nested tables for dotted keys
				setNestedLuaKey(l, secTable, name, val, keepMeta)
			} else {
				if keepMeta {
					luaIniAppendOrder(l, secTable, name)
					if subTbl, ok := secTable.RawGetString(name).(*lua.LTable); ok {
						subTbl.RawSetString("__value", val)
					} else {
						secTable.RawSetString(name, val)
					}
				} else {
					secTable.RawSetString(name, val)
				}
			}
		}
		sectionName := strings.TrimSpace(sec.Name())
		if normalizeSections {
			sectionName = normalizeSectionName(sec.Name())
		}
		t.RawSetString(sectionName, secTable)
	}
	return t
}

func isLuaArrayTable(t *lua.LTable) bool {
	if t == nil {
		return false
	}
	n := t.Len()
	if n == 0 {
		// Treat empty tables as objects by default. This is safer for INI,
		// where empty arrays/objects are otherwise ambiguous.
		return false
	}
	isArray := true
	t.ForEach(func(k, _ lua.LValue) {
		if !isArray {
			return
		}
		num, ok := k.(lua.LNumber)
		if !ok {
			isArray = false
			return
		}
		f := float64(num)
		if f < 1 || f != math.Trunc(f) || int(f) > n {
			isArray = false
		}
	})
	return isArray
}

func needsIniQuotes(s string) bool {
	if s == "" {
		return true
	}
	trimmed := strings.TrimSpace(s)
	if trimmed != s {
		return true
	}
	if strings.ContainsAny(s, ",\"'") {
		return true
	}
	switch strings.ToLower(s) {
	case "true", "false":
		return true
	}
	if _, err := strconv.ParseInt(s, 0, 64); err == nil {
		return true
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	return false
}

func encodeIniString(s string) string {
	if needsIniQuotes(s) {
		return strconv.Quote(s)
	}
	return s
}

func luaIniScalarString(v lua.LValue) (string, error) {
	switch x := v.(type) {
	case *lua.LNilType:
		return "", nil
	case lua.LBool:
		if bool(x) {
			return "true", nil
		}
		return "false", nil
	case lua.LNumber:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", fmt.Errorf("saveIni: NaN/Inf not permitted in INI numbers")
		}
		f = RoundFloat(f, 6)
		if f == math.Trunc(f) {
			return strconv.FormatInt(int64(f), 10), nil
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	case lua.LString:
		return encodeIniString(string(x)), nil
	default:
		return "", fmt.Errorf("saveIni: unsupported INI scalar type %T", v)
	}
}

func luaIniValueString(v lua.LValue) (string, error) {
	if tbl, ok := v.(*lua.LTable); ok {
		if !isLuaArrayTable(tbl) {
			return "", fmt.Errorf("saveIni: nested non-array table must be flattened as dotted keys")
		}
		parts := make([]string, 0, tbl.Len())
		for i := 1; i <= tbl.Len(); i++ {
			s, err := luaIniScalarString(tbl.RawGetInt(i))
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, ", "), nil
	}
	return luaIniScalarString(v)
}

func flattenLuaIniSection(tbl *lua.LTable, prefix string, out map[string]string) error {
	if tbl == nil {
		return nil
	}
	var errRet error
	tbl.ForEach(func(k, v lua.LValue) {
		if errRet != nil {
			return
		}
		ks, ok := k.(lua.LString)
		if !ok {
			errRet = fmt.Errorf("saveIni: INI keys must be strings, got %T", k)
			return
		}
		key := string(ks)
		fullKey := key
		if prefix != "" {
			fullKey = prefix + "." + key
		}
		if sub, ok := v.(*lua.LTable); ok && !isLuaArrayTable(sub) {
			if err := flattenLuaIniSection(sub, fullKey, out); err != nil {
				errRet = err
			}
			return
		}
		s, err := luaIniValueString(v)
		if err != nil {
			errRet = fmt.Errorf("%v (key %q)", err, fullKey)
			return
		}
		out[fullKey] = s
	})
	return errRet
}

func luaTableToIniFile(root *lua.LTable) (*ini.File, error) {
	f := ini.Empty()
	if root == nil {
		return f, nil
	}
	sections := make(map[string]*lua.LTable)
	sectionNames := make([]string, 0)
	root.ForEach(func(k, v lua.LValue) {
		ks, ok := k.(lua.LString)
		if !ok {
			return
		}
		secTbl, ok := v.(*lua.LTable)
		if !ok {
			return
		}
		name := strings.TrimSpace(string(ks))
		sections[name] = secTbl
		sectionNames = append(sectionNames, name)
	})
	sort.Strings(sectionNames)
	for _, sectionName := range sectionNames {
		secTbl := sections[sectionName]
		iniSectionName := sectionName
		if strings.EqualFold(sectionName, "default") {
			iniSectionName = ini.DEFAULT_SECTION
		}
		sec, err := f.NewSection(iniSectionName)
		if err != nil {
			return nil, fmt.Errorf("saveIni: create section %q: %w", sectionName, err)
		}
		flat := make(map[string]string)
		if err := flattenLuaIniSection(secTbl, "", flat); err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(flat))
		for k := range flat {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, err := sec.NewKey(k, flat[k]); err != nil {
				return nil, fmt.Errorf("saveIni: create key %q in section %q: %w", k, sectionName, err)
			}
		}
	}
	return f, nil
}

func jsonToLuaValue(L *lua.LState, r io.Reader) (lua.LValue, error) {
	var data any
	dec := json.NewDecoder(r)
	dec.UseNumber() // key to get json.Number instead of float64
	if err := dec.Decode(&data); err != nil {
		return lua.LNil, err
	}
	return toLValue(L, data), nil
}

func luaToJsonValue(v lua.LValue, seen map[*lua.LTable]struct{}) (any, error) {
	if v == lua.LNil {
		return nil, nil
	}
	switch x := v.(type) {
	case lua.LBool:
		return bool(x), nil
	case lua.LNumber:
		return luaNumberToJson(x)
	case lua.LString:
		return string(x), nil
	case *lua.LTable:
		// circular detection
		if _, ok := seen[x]; ok {
			return nil, fmt.Errorf("jsonEncode: circular reference detected")
		}
		if seen == nil {
			seen = make(map[*lua.LTable]struct{}, 8)
		}
		seen[x] = struct{}{}
		defer delete(seen, x)

		// Decide array vs object
		// Array if keys are exactly 1..n with no holes and NO extra non-integer keys.
		n := x.Len() // gopher-lua's raw length (#) of array part
		isArray := true

		// Quick check: if any non 1..n key exists, it's an object
		x.ForEach(func(k, _ lua.LValue) {
			if !isArray {
				return
			}
			switch kk := k.(type) {
			case lua.LNumber:
				f := float64(kk)
				if f < 1 || f != math.Trunc(f) || int(f) > n {
					isArray = false
				}
			case lua.LString:
				isArray = false
			default:
				// keys like booleans, tables, functions => treat as object
				isArray = false
			}
		})

		if isArray {
			// Encode as []any of length n
			arr := make([]any, n)
			for i := 1; i <= n; i++ {
				item, err := luaToJsonValue(x.RawGetInt(i), seen)
				if err != nil {
					return nil, err
				}
				arr[i-1] = item
			}
			return arr, nil
		}

		// Encode as map[string]any
		obj := make(map[string]any)
		x.ForEach(func(k, v lua.LValue) {
			key := luaKeyToString(k)
			val, err := luaToJsonValue(v, seen)
			if err != nil {
				// capture error by storing a sentinel, then overwrite below
				obj["__ERROR__"] = err.Error()
				return
			}
			obj[key] = val
		})
		if errStr, bad := obj["__ERROR__"]; bad {
			return nil, fmt.Errorf("%v", errStr)
		}
		return obj, nil

	case *lua.LUserData:
		// If you need to support userdata, customize here.
		// Default: refuse (safer than stringifying).
		return nil, fmt.Errorf("jsonEncode: cannot encode userdata (%T)", x.Value)

	case *lua.LFunction, *lua.LChannel:
		return nil, fmt.Errorf("jsonEncode: unsupported Lua type %T", x)

	default:
		// Shouldn't happen, but be defensive.
		return nil, fmt.Errorf("jsonEncode: unknown Lua type %T", v)
	}
}

func luaNumberToJson(n lua.LNumber) (any, error) {
	f := float64(n)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("jsonEncode: NaN/Inf not permitted in JSON numbers")
	}
	// Emit as integer when possible to avoid "1.0" in output
	if f == math.Trunc(f) {
		// Prefer int64 if in range
		if f >= float64(math.MinInt64) && f <= float64(math.MaxInt64) {
			return int64(f), nil
		}
		// Large positive integers can be encoded as uint64 (JSON number)
		if f >= 0 && f <= float64(^uint64(0)) {
			return uint64(f), nil
		}
		// Fall through to float64 if out of range
	}
	return f, nil
}

func luaKeyToString(k lua.LValue) string {
	switch kk := k.(type) {
	case lua.LString:
		return string(kk)
	case lua.LNumber:
		f := float64(kk)
		if f == math.Trunc(f) {
			// integer-like; avoid "1.0" keys
			return strconv.FormatInt(int64(f), 10)
		}
		// non-integer numeric key
		return strconv.FormatFloat(f, 'f', -1, 64)
	default:
		return k.String() // fallback
	}
}

// Lua table of a Button Setup: name, type ("keyboard" or "controller") and one binding
// per engine button. Keyboard setups bind keys and add the analog emulation keys (LS_X-, ..., RT).
func setupTable(l *lua.LState, id string, p *ButtonSetupProperties) *lua.LTable {
	t := l.NewTable()
	t.RawSetString("id", lua.LString(id))
	t.RawSetString("name", lua.LString(p.Name))
	t.RawSetString("type", lua.LString(setupController))
	for _, name := range p.buttonNames() {
		t.RawSetString(name, lua.LString(p.binding(p.Buttons[name])))
	}
	if p.keyboard() {
		t.RawSetString("type", lua.LString(setupKeyboard))
		for _, name := range keyboardAxisNames {
			t.RawSetString(name, lua.LString(p.binding(p.Axes[strings.ToLower(name)])))
		}
	}
	return t
}

// Reads a Button Setup table. Unknown controls and keys become unbound.
func setupFromTable(t *lua.LTable) *ButtonSetupProperties {
	p := &ButtonSetupProperties{
		Name:    strings.TrimSpace(lua.LVAsString(t.RawGetString("name"))),
		Type:    setupController,
		Buttons: make(map[string]string),
		Axes:    make(map[string]string),
	}
	if strings.EqualFold(lua.LVAsString(t.RawGetString("type")), setupKeyboard) {
		p.Type = setupKeyboard
	}
	t.ForEach(func(key, value lua.LValue) {
		name := strings.ToLower(lua.LVAsString(key))
		if setupButtonMask(name) != 0 {
			p.Buttons[name] = p.binding(lua.LVAsString(value))
		} else if p.keyboard() && keyboardAxisBit(parseVirtualControl(name)) >= 0 {
			p.Axes[name] = p.binding(lua.LVAsString(value))
		}
	})
	return p
}

// Lua table of a Controller Mapping: one physical input per virtual control.
func mappingTable(l *lua.LState, m ControllerMapping) *lua.LTable {
	t := l.NewTable()
	for i, token := range m {
		if token == "" {
			token = "-"
		}
		t.RawSetString(virtualControlNames[i], lua.LString(token))
	}
	return t
}

// Reads a Controller Mapping table. Gamepads can have both SDL controls and joystick bindings.
func mappingFromTable(t *lua.LTable, device *InputDevice) ControllerMapping {
	var m ControllerMapping
	for i := range m {
		token := strings.TrimSpace(lua.LVAsString(t.RawGetString(virtualControlNames[i])))
		if device.Joy < 0 {
			token = keyboardBinding(token)
		} else if !isRawControl(token) {
			token = parseVirtualControl(token).String()
		}
		m[i] = token
	}
	return m
}

// Reads the player argument of getAction/getActionTime: a 1-based slot, a table of slots, or -1 for all.
func actionPlayers(l *lua.LState) []int {
	var players []int
	switch v := l.Get(1).(type) {
	case *lua.LTable:
		v.ForEach(func(_ lua.LValue, val lua.LValue) {
			if n, ok := val.(lua.LNumber); ok && int(n) >= 1 {
				players = append(players, int(n)-1)
			}
		})
	case lua.LNumber:
		if int(v) == -1 {
			players = []int{-1}
		} else if int(v) >= 1 {
			players = []int{int(v) - 1}
		}
	}
	return players
}

// Collects action tokens from string or table arguments.
func actionTokens(l *lua.LState) []string {
	var tokens []string
	for i := 2; i <= l.GetTop(); i++ {
		switch t := l.Get(i).(type) {
		case *lua.LTable:
			t.ForEach(func(_ lua.LValue, v lua.LValue) {
				if s, ok := v.(lua.LString); ok {
					tokens = append(tokens, string(s))
				}
			})
		case lua.LString:
			tokens = append(tokens, string(t))
		}
	}
	return tokens
}

// Reads a batchDraw item, for drawing and for mouse hits.
func luaDrawAnim(item *lua.LTable) *Anim {
	luaAnim := item.RawGetString("anim")
	ud, ok := luaAnim.(*lua.LUserData)
	if !ok {
		return nil
	}

	anim, ok := ud.Value.(*Anim)
	if !ok {
		return nil
	}

	x := float32(lua.LVAsNumber(item.RawGetString("x")))
	y := float32(lua.LVAsNumber(item.RawGetString("y")))
	facing := float32(lua.LVAsNumber(item.RawGetString("facing")))

	aSnap := *anim
	aSnap.SetPos(anim.offsetInit[0], anim.offsetInit[1])
	aSnap.AddPos(x, y)
	aSnap.facing = facing

	if v := item.RawGetString("scale"); v.Type() == lua.LTTable {
		sTbl := v.(*lua.LTable)
		sclX := float32(lua.LVAsNumber(sTbl.RawGetInt(1)))
		sclY := float32(lua.LVAsNumber(sTbl.RawGetInt(2)))
		if sclX != 0 || sclY != 0 {
			(&aSnap).SetScale(sclX, sclY)
		}
	}

	if v := item.RawGetString("xshear"); v != lua.LNil {
		aSnap.xshear = float32(lua.LVAsNumber(v))
	}

	if v := item.RawGetString("angle"); v != lua.LNil {
		aSnap.rot.angle = float32(lua.LVAsNumber(v))
	}
	if v := item.RawGetString("xangle"); v != lua.LNil {
		aSnap.rot.xangle = float32(lua.LVAsNumber(v))
	}
	if v := item.RawGetString("yangle"); v != lua.LNil {
		aSnap.rot.yangle = float32(lua.LVAsNumber(v))
	}

	if v := item.RawGetString("projection"); v != lua.LNil {
		switch v.Type() {
		case lua.LTNumber:
			aSnap.projection = int32(lua.LVAsNumber(v))
		case lua.LTString:
			if p, ok := parseProjection(v.String()); ok {
				aSnap.projection = int32(p)
			}
		}
	}

	if v := item.RawGetString("focallength"); v != lua.LNil {
		aSnap.fLength = float32(lua.LVAsNumber(v))
	}

	layerVal := item.RawGetString("layerno")
	layer := aSnap.layerno
	if layerVal != lua.LNil {
		layer = int16(lua.LVAsNumber(layerVal))
	}

	aSnap.layerno = layer
	return &aSnap
}

func luaRandom(l *lua.LState, next func() int32) int {
	r := float64(next())
	if nilArg(l, 1) {
		l.Push(lua.LNumber(r / float64(IMax)))
		return 1
	}
	min, max := 1.0, math.Floor(float64(l.CheckNumber(1)))
	if !nilArg(l, 2) {
		min, max = max, math.Floor(float64(l.CheckNumber(2)))
	}
	if max < min {
		l.RaiseError("bad argument #2 to 'random' (interval is empty)")
	}
	n := max - min + 1
	if math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 || n > float64(IMax) {
		l.RaiseError("bad argument to 'random' (interval is too large)")
	}
	l.Push(lua.LNumber(min + math.Floor(r/(math.Floor(float64(IMax)/n)+1))))
	return 1
}

// Compiles and executes a temporary ZSS state controller block
// against the specified character.
func runStateController(target *Char, src string) error {
	if target == nil {
		return fmt.Errorf("runStateController: target is nil")
	}

	pn := target.playerNo
	if pn < 0 || pn >= len(sys.cgi) {
		return fmt.Errorf("runStateController: invalid player number: %d", pn)
	}

	// Use the target player's existing command list
	root := sys.getCharRoot(pn)
	if root == nil {
		return fmt.Errorf("runStateController: player %d does not exist", pn)
	}
	if root.cmd == nil || pn >= len(root.cmd) {
		return fmt.Errorf("runStateController: command list is unavailable for player %d", pn)
	}

	// This function is intended to be called from the system Lua debug input
	// outside normal bytecode execution
	if len(sys.bcVarStack) != 0 || len(sys.bcStack) != 0 {
		return fmt.Errorf("runStateController: bytecode is already executing")
	}

	cc := newCharCompiler()
	cc.playerNo = pn
	cc.targetGi = &sys.cgi[pn]
	cc.cmdl = &root.cmd[pn]

	states := make(map[int32]*StateBytecode, 1)

	const stateNo int32 = 0
	zss := fmt.Sprintf(
		"[Statedef %d]\n"+
			"ignorehitpause {\n"+
			"%s\n"+
			"}\n",
		stateNo,
		src,
	)

	if err := cc.stateCompileZSS(
		states,
		"<debug>",
		zss,
		sys.cgi[pn].constants,
	); err != nil {
		return fmt.Errorf("runStateController: compile error: %w", err)
	}

	sb, ok := states[stateNo]
	if !ok {
		return fmt.Errorf("runStateController: temporary state was not generated")
	}

	// StateBytecode.run changes these globals while evaluating the
	// controller. Restore them after the debug command finishes.
	oldWorkingState := sys.workingState
	oldWorkingChar := sys.workingChar
	oldBCVar := sys.bcVar
	oldSctrlIndex := target.currentSctrlIndex

	defer func() {
		sys.workingState = oldWorkingState
		sys.workingChar = oldWorkingChar
		sys.bcVar = oldBCVar
		target.currentSctrlIndex = oldSctrlIndex
	}()

	sb.run(target)

	return nil
}

// Two games on one PC can start recording in the same second.
// Never share a file, or their writes mix and the replay breaks.
func createReplayFile(path string) *os.File {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; i < 100; i++ {
		name := path
		if i > 1 {
			name = fmt.Sprintf("%s_%d%s", base, i, ext)
		}
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0666)
		if err == nil {
			return f
		}
		if !os.IsExist(err) {
			return nil
		}
	}
	return nil
}

// -------------------------------------------------------------------------------------------------
// Register external functions to be called from Lua scripts
func systemScriptInit(l *lua.LState) {
	triggerRedirection(l)
	triggerFunctions(l)
	mathLib := l.GetGlobal("math")
	l.SetField(mathLib, "random", l.NewFunction(func(l *lua.LState) int { return luaRandom(l, Random) }))
	// The engine owns the synchronized seed; scripts cannot reseed it.
	l.SetField(mathLib, "randomseed", l.NewFunction(func(l *lua.LState) int { return 0 }))
	// Never saved or synchronized, so only for looks that can't change shared state.
	localRand := rand.New(rand.NewSource(time.Now().UnixNano()))
	luaRegister(l, "addChar", func(l *lua.LState) int {
		if sc := sys.sel.AddChar(strArg(l, 1)); sc != nil {
			if !nilArg(l, 2) {
				entries := SplitAndTrim(StripComment(strArg(l, 2)), ",")
				if sc.scp == nil {
					sc.scp = newSelectCharParams()
				}
				sc.scp.AppendParams(entries)
				// Feed normalized music params to Music
				sc.selectMusic.AppendParams(sc.scp.MusicEntries())
			}
			l.Push(lua.LBool(true))
		} else {
			l.Push(lua.LBool(false))
		}
		return 1
	})
	luaRegister(l, "addHotkey", func(*lua.LState) int {
		l.Push(lua.LBool(func() bool {
			k := StringToKey(strArg(l, 1))
			if k == KeyUnknown {
				return false
			}
			sk := *NewShortcutKey(k, boolArg(l, 2), boolArg(l, 3), boolArg(l, 4))
			sys.shortcutScripts[sk] = &ShortcutScript{Pause: boolArg(l, 5), DebugKey: boolArg(l, 6), Script: strArg(l, 7)}
			return true
		}()))
		return 1
	})
	luaRegister(l, "addStage", func(l *lua.LState) int {
		if ss, err := sys.sel.AddStage(strArg(l, 1)); err == nil {
			if !nilArg(l, 2) {
				entries := SplitAndTrim(StripComment(strArg(l, 2)), ",")
				if ss.ssp == nil {
					ss.ssp = newSelectStageParams()
				}
				ss.ssp.AppendParams(entries)
				// Feed normalized music params to Music.
				ss.music.AppendParams(ss.ssp.MusicEntries())
			}
			l.Push(lua.LBool(true))
		} else {
			l.Push(lua.LBool(false))
		}
		return 1
	})
	luaRegister(l, "animAddPos", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.AddPos(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animApplyVel", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		src, ok := toUserData(l, 2).(*Anim)
		if !ok {
			userDataError(l, 2, src)
		}
		a.velocityInit = src.velocityInit
		a.xvel, a.yvel = src.xvel, src.yvel
		a.vel = src.vel
		return 0
	})
	luaRegister(l, "animCopy", func(l *lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		if a == nil {
			l.Push(lua.LNil)
			return 1
		}
		l.Push(newUserData(l, a.Copy()))
		return 1
	})
	luaRegister(l, "animDebug", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		str := ""
		if !nilArg(l, 2) {
			str = strArg(l, 2)
		}
		fmt.Printf("%s *Anim=%p %+v\n", str, a, *a)
		if a.anim == nil {
			fmt.Printf("%s *Animation=nil\n", str)
		} else {
			fmt.Printf("%s *Animation=%p %+v\n", str, a.anim, *a.anim)
		}
		return 0
	})
	luaRegister(l, "animDraw", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		layer := a.layerno
		if !nilArg(l, 2) {
			layer = int16(numArg(l, 2))
		}
		if a.anim == nil {
			return 0
		}
		aSnap := *a
		transType, srcAlpha, dstAlpha := a.anim.transType, a.anim.srcAlpha, a.anim.dstAlpha
		layerLocal := layer
		sys.luaQueueLayerDraw(int(layerLocal), func() {
			// Keep frame updates, but preserve the alpha selected when the draw was queued.
			aSnap.anim = aSnap.anim.ShallowCopy()
			aSnap.anim.transType, aSnap.anim.srcAlpha, aSnap.anim.dstAlpha = transType, srcAlpha, dstAlpha
			(&aSnap).Draw(layerLocal)
		})
		if !nilArg(l, 3) && boolArg(l, 3) {
			l.Push(newUserData(l, &aSnap))
			return 1
		}
		return 0
	})
	luaRegister(l, "animGetLength", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		var length, totaltime int32
		if a.anim != nil {
			length = a.GetLength()
			totaltime = a.anim.totaltime
		}
		l.Push(lua.LNumber(length))
		l.Push(lua.LNumber(totaltime))
		return 2
	})
	luaRegister(l, "animGetPreloadedCharData", func(l *lua.LState) int {
		ch := sys.sel.GetChar(int(numArg(l, 1)))
		var anim *Animation
		if ch != nil {
			anim = ch.anims.get(int32(numArg(l, 2)), int32(numArg(l, 3)))
		}
		if anim != nil {
			a := NewAnim(nil, "")
			a.anim = anim
			if !nilArg(l, 4) && !boolArg(l, 4) && a.anim.totaltime == a.anim.looptime {
				a.anim.totaltime = -1
				a.anim.looptime = 0
			}
			l.Push(newUserData(l, a))
			return 1
		}
		return 0
	})
	luaRegister(l, "animGetPreloadedStageData", func(l *lua.LState) int {
		st := sys.sel.GetStage(int(numArg(l, 1)))
		var anim *Animation
		if st != nil {
			anim = st.anims.get(int32(numArg(l, 2)), int32(numArg(l, 3)))
		}
		if anim != nil {
			a := NewAnim(nil, "")
			a.anim = anim
			if !nilArg(l, 4) && !boolArg(l, 4) && a.anim.totaltime == a.anim.looptime {
				a.anim.totaltime = -1
				a.anim.looptime = 0
			}
			l.Push(newUserData(l, a))
			return 1
		}
		return 0
	})
	luaRegister(l, "animGetSpriteInfo", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		if len(a.anim.frames) == 0 {
			return 0
		}
		var spr *Sprite
		if !nilArg(l, 3) {
			spr = a.anim.sff.GetSprite(uint16(numArg(l, 2)), uint16(numArg(l, 3)))
		} else {
			spr = a.anim.spr
		}
		if spr == nil {
			return 0
		}
		tbl := l.NewTable()
		tbl.RawSetString("Group", lua.LNumber(spr.Group))
		tbl.RawSetString("Number", lua.LNumber(spr.Number))
		subt := l.NewTable()
		for k, v := range spr.Size {
			subt.RawSetInt(k+1, lua.LNumber(v))
		}
		tbl.RawSetString("Size", subt)
		subt = l.NewTable()
		for k, v := range spr.Offset {
			subt.RawSetInt(k+1, lua.LNumber(v))
		}
		tbl.RawSetString("Offset", subt)
		tbl.RawSetString("palidx", lua.LNumber(spr.palidx))
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "animLoadPalettes", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
			return 0
		}
		if sys.usePalette == true {
			slot := 0
			if !nilArg(l, 3) {
				slot = int(numArg(l, 3))
				if slot < 1 || slot > sys.cfg.Config.PaletteMax {
					return 0
				}
			}
			a.anim.sff.loadActPalettes(int(numArg(l, 2)), slot)
		}
		return 0
	})
	luaRegister(l, "animNew", func(*lua.LState) int {
		s, ok := toUserData(l, 1).(*Sff)
		if !ok {
			s = newSff(SffTypeOther)
			//userDataError(l, 1, s)
		}
		var anim *Anim
		switch l.Get(2).Type() {
		case lua.LTString:
			// Parse inline AIR text
			act := strArg(l, 2)
			anim = NewAnim(s, act)
			if anim == nil {
				l.RaiseError("\nFailed to read the data: %v\n", act)
			}
		case lua.LTUserData:
			// Accept *Animation
			a2, ok := toUserData(l, 2).(*Animation)
			if !ok {
				userDataError(l, 2, a2)
			}
			anim = NewAnim(nil, "")
			anim.anim = a2.ShallowCopy()
			if anim.anim == nil {
				l.RaiseError("\nanimNew: *Animation is nil\n")
			}
			// Ensure required pointers are present
			if anim.anim.sff == nil {
				anim.anim.sff = s
			}
			if anim.anim.palettedata == nil && anim.anim.sff != nil {
				anim.anim.palettedata = &anim.anim.sff.palList
			}
			// Start from the beginning for a "new" Anim instance
			anim.anim.Reset()
		default:
			l.RaiseError("\nanimNew: expected string or *Animation, got %v\n", l.Get(2).Type())
		}
		l.Push(newUserData(l, anim))
		return 1
	})
	luaRegister(l, "animPaletteCopy", func(l *lua.LState) int {
		if nilArg(l, 1) {
			l.Push(lua.LNil)
			return 1
		}
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		if !a.PaletteCopy() {
			l.Push(lua.LNil)
		} else {
			l.Push(l.Get(1))
		}
		return 1
	})
	luaRegister(l, "animPaletteGet", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		palIdx := paletteIndexArg(l, 2, a.anim.palettedata)
		pal := a.anim.palettedata.palettes[palIdx]
		tbl := l.NewTable()
		for k, v := range pal {
			col := l.NewTable()
			// R, G, B, A
			col.RawSetInt(1, lua.LNumber(v&0x000000FF))
			col.RawSetInt(2, lua.LNumber(v&0x0000FF00>>8))
			col.RawSetInt(3, lua.LNumber(v&0x00FF0000>>16))
			col.RawSetInt(4, lua.LNumber(v&0xFF000000>>24))
			tbl.RawSetInt(k+1, col)
		}
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "animPaletteSet", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		palIdx := paletteIndexArg(l, 2, a.anim.palettedata)
		palData := a.anim.palettedata.palettes[palIdx]
		tableArg(l, 3).ForEach(func(key, value lua.LValue) {
			var color uint32
			switch v := value.(type) {
			case *lua.LTable:
				// animPaletteGet to uint32
				color += uint32((int(lua.LVAsNumber(v.RawGetInt(1))) & 0xff))
				color += uint32((int(lua.LVAsNumber(v.RawGetInt(2))) & 0xff) << 8)
				color += uint32((int(lua.LVAsNumber(v.RawGetInt(3))) & 0xff) << 16)
				color += uint32((int(lua.LVAsNumber(v.RawGetInt(4))) & 0xff) << 24)
				palData[int(lua.LVAsNumber(key))-1] = color
			}
		})
		a.anim.palettedata.SetSource(palIdx, palData)
		a.anim.palettedata.PalTex[palIdx] = NewTextureFromPalette(palData)
		return 0
	})
	luaRegister(l, "animPrepare", func(l *lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
			return 0
		}
		if sys.usePalette {
			// A preloaded sprite may still be waiting for its texture upload
			sys.runMainThreadTask()
			copyAnim := a.Copy()
			l.Push(newUserData(l, copyAnim))
		} else {
			l.Push(newUserData(l, a))
		}
		return 1
	})
	luaRegister(l, "animReset", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		// If no table provided reset everything.
		if nilArg(l, 2) {
			a.Reset()
			return 0
		}
		// Apply actions as we encounter valid keys.
		tableArg(l, 2).ForEach(func(key, value lua.LValue) {
			switch v := value.(type) {
			case lua.LString:
				k := strings.ToLower(string(v))
				switch k {
				case "anim":
					if a.anim != nil {
						a.anim.Reset()
					}
				case "pos":
					a.SetPos(a.offsetInit[0], a.offsetInit[1])
				case "scale":
					a.SetScale(a.scaleInit[0], a.scaleInit[1])
				case "window":
					a.SetWindow(a.windowInit)
				case "velocity":
					a.SetVelocity(a.velocityInit[0], a.velocityInit[1])
				case "palfx":
					if a.palfx != nil {
						a.palfx.clear()
					}
				default:
					l.RaiseError("\nInvalid table key: %v\n", k)
				}
			default:
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", value))
			}
		})
		return 0
	})
	luaRegister(l, "animSetAccel", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetAccel(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetAlpha", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetAlpha(int16(numArg(l, 2)), int16(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetAngle", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.rot.angle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetAnimation", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}

		switch l.Get(2).Type() {
		case lua.LTString:
			act := strArg(l, 2)
			// Need an SFF to parse AIR text.
			var sff *Sff
			if a.anim != nil {
				sff = a.anim.sff
			}
			if sff == nil {
				l.RaiseError("\nanimSetAnimation: cannot set from string without a valid SFF (create with animNew(sff, ...) or pass *Animation)\n")
			}
			tmp := NewAnim(sff, act)
			if tmp == nil {
				l.RaiseError("\nFailed to read the data: %v\n", act)
			}
			a.anim = tmp.anim
			if a.anim != nil {
				a.anim.Reset()
			}
		case lua.LTUserData:
			a2, ok := toUserData(l, 2).(*Animation)
			if !ok {
				userDataError(l, 2, a2)
			}
			na := a2.ShallowCopy()
			if na == nil {
				l.RaiseError("\nanimSetAnimation: *Animation is nil\n")
			}
			// Preserve/repair required pointers if missing
			if na.sff == nil && a.anim != nil && a.anim.sff != nil {
				na.sff = a.anim.sff
			}
			if na.palettedata == nil && na.sff != nil {
				na.palettedata = &na.sff.palList
			}
			na.Reset()
			a.anim = na
		default:
			l.RaiseError("\nanimSetAnimation: expected string or *Animation, got %v\n", l.Get(2).Type())
		}
		// Allow update immediately after swapping animations
		a.lastUpdateFrame = -1
		// If swapping to a shared Animation that may have advanced this frame elsewhere, clear the stamp
		if a.anim != nil {
			a.anim.lastActionFrame = -1
		}
		return 0
	})
	luaRegister(l, "animSetColorKey", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetColorKey(int16(numArg(l, 2)))
		return 0
	})
	luaRegister(l, "animSetColorPalette", func(*lua.LState) int {
		a, _ := toUserData(l, 1).(*Anim)
		palNum := int(numArg(l, 2))
		palIdx := a.anim.palettedata.SelectablePalIndex(palNum)
		a.setPaletteIndex(palIdx)
		l.Push(newUserData(l, a))
		return 1
	})
	luaRegister(l, "animSetFacing", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.facing = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetFocalLength", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.fLength = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetFriction", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.friction[0] = float32(numArg(l, 2))
		a.friction[1] = float32(numArg(l, 3))
		return 0
	})
	luaRegister(l, "animSetLayerno", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.layerno = int16(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetLocalcoord", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetLocalcoord(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetMaxDist", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetMaxDist(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetPalFX", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		tableArg(l, 2).ForEach(func(key, value lua.LValue) {
			switch k := key.(type) {
			case lua.LString:
				switch strings.ToLower(string(k)) {
				case "time":
					a.palfx.time = int32(lua.LVAsNumber(value))
				case "add":
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							a.palfx.add[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
				case "mul":
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							a.palfx.mul[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
				case "sinadd":
					var s [4]int32
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
					if s[3] < 0 {
						a.palfx.sinadd[0] = -s[0]
						a.palfx.sinadd[1] = -s[1]
						a.palfx.sinadd[2] = -s[2]
						a.palfx.cycletime[0] = -s[3]
					} else {
						a.palfx.sinadd[0] = s[0]
						a.palfx.sinadd[1] = s[1]
						a.palfx.sinadd[2] = s[2]
						a.palfx.cycletime[0] = s[3]
					}
				case "sinmul":
					var s [4]int32
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
					if s[3] < 0 {
						a.palfx.sinmul[0] = -s[0]
						a.palfx.sinmul[1] = -s[1]
						a.palfx.sinmul[2] = -s[2]
						a.palfx.cycletime[1] = -s[3]
					} else {
						a.palfx.sinmul[0] = s[0]
						a.palfx.sinmul[1] = s[1]
						a.palfx.sinmul[2] = s[2]
						a.palfx.cycletime[1] = s[3]
					}
				case "sincolor":
					var s [2]int32
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
					if s[1] < 0 {
						a.palfx.sincolor = -s[0]
						a.palfx.cycletime[2] = -s[1]
					} else {
						a.palfx.sincolor = s[0]
						a.palfx.cycletime[2] = s[1]
					}
				case "sinhue":
					var s [2]int32
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
					if s[1] < 0 {
						a.palfx.sinhue = -s[0]
						a.palfx.cycletime[3] = -s[1]
					} else {
						a.palfx.sinhue = s[0]
						a.palfx.cycletime[3] = s[1]
					}
				case "sinscroll":
					var s [2]int32
					switch v := value.(type) {
					case *lua.LTable:
						v.ForEach(func(key2, value2 lua.LValue) {
							s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
						})
					}
					if s[1] < 0 {
						a.palfx.sinscroll = -s[0]
						a.palfx.cycletime[4] = -s[1]
					} else {
						a.palfx.sinscroll = s[0]
						a.palfx.cycletime[4] = s[1]
					}
				case "waveform":
					var ok bool
					if a.palfx.waveform, ok = palFXWaveform(lua.LVAsString(value)); !ok {
						l.RaiseError("\nInvalid waveform: %v\n", lua.LVAsString(value))
					}
				case "invertall":
					a.palfx.invertall = lua.LVAsNumber(value) == 1
				case "invertblend":
					a.palfx.invertblend = int32(lua.LVAsNumber(value))
				case "color":
					a.palfx.color = float32(lua.LVAsNumber(value)) / 256
				case "hue":
					a.palfx.hue = float32(lua.LVAsNumber(value)) / 512
				case "scroll":
					a.palfx.scroll = float32(lua.LVAsNumber(value)) / 256
				default:
					l.RaiseError("\nInvalid table key: %v\n", k)
				}
			default:
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", key))
			}
		})
		return 0
	})
	luaRegister(l, "animSetPos", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		x, y := a.offsetInit[0], a.offsetInit[1]
		if !nilArg(l, 2) {
			x = float32(numArg(l, 2))
		}
		if !nilArg(l, 3) {
			y = float32(numArg(l, 3))
		}
		a.SetPos(x, y)
		return 0
	})
	luaRegister(l, "animSetProjection", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		switch l.Get(2).Type() {

		case lua.LTNumber:
			a.projection = int32(numArg(l, 2))

		case lua.LTString:
			if p, ok := parseProjection(l.Get(2).String()); ok {
				a.projection = int32(p)
			}
		}
		return 0
	})
	luaRegister(l, "animSetScale", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetScale(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetTile", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		var tx, ty int32
		if boolArg(l, 2) {
			tx = 1
		}
		if boolArg(l, 3) {
			ty = 1
		}
		var sx, sy int32
		if !nilArg(l, 4) {
			sx = int32(numArg(l, 4))
			if !nilArg(l, 5) {
				sy = int32(numArg(l, 5))
			} else {
				sy = sx
			}
		}
		a.SetTile(tx, ty, sx, sy)
		return 0
	})
	luaRegister(l, "animSetTrans", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		var alpha []int32
		if !nilArg(l, 3) {
			alpha = []int32{int32(numArg(l, 3)), int32(numArg(l, 4))}
		}
		if a.anim != nil {
			a.SetTrans(transBlend(strArg(l, 2), alpha))
		}
		return 0
	})
	luaRegister(l, "animSetVelocity", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetVelocity(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "animSetWindow", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.SetWindow([4]float32{float32(numArg(l, 2)), float32(numArg(l, 3)), float32(numArg(l, 4)), float32(numArg(l, 5))})
		return 0
	})
	luaRegister(l, "animSetXAngle", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.rot.xangle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetXShear", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.xshear = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animSetYAngle", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		a.rot.yangle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "animUpdate", func(*lua.LState) int {
		a, ok := toUserData(l, 1).(*Anim)
		if !ok {
			userDataError(l, 1, a)
		}
		force := false
		if !nilArg(l, 2) {
			force = boolArg(l, 2)
		}
		a.Update(force)
		return 0
	})
	luaRegister(l, "applyVideoSettings", func(l *lua.LState) int {
		if err := sys.applyVideoSettings(!nilArg(l, 1) && boolArg(l, 1)); err != nil {
			l.Push(lua.LFalse)
			l.Push(lua.LString(err.Error()))
			return 2
		}
		l.Push(lua.LTrue)
		l.Push(lua.LNil)
		return 2
	})
	luaRegister(l, "batchDraw", func(*lua.LState) int {
		tbl := l.ToTable(1)
		if tbl == nil {
			l.RaiseError("batchDraw requires a table as its first argument")
			return 0
		}

		tbl.ForEach(func(_, val lua.LValue) {
			item, ok := val.(*lua.LTable)
			if !ok {
				return
			}

			aSnap := luaDrawAnim(item)
			if aSnap == nil {
				return
			}
			layer := aSnap.layerno
			layerLocal := layer
			sys.luaQueueLayerDraw(int(layerLocal), func() {
				aSnap.Draw(layerLocal)
			})
		})
		return 0
	})
	luaRegister(l, "bgDebug", func(*lua.LState) int {
		bg, ok := toUserData(l, 1).(*BGDef)
		if !ok {
			userDataError(l, 1, bg)
		}
		str := ""
		if !nilArg(l, 2) {
			str = strArg(l, 2)
		}
		fmt.Printf("%s *BGDef=%p %+v\n", str, bg, *bg)
		for i, v := range bg.bg {
			if v == nil {
				fmt.Printf("%s bg.bg[%d]=nil\n", str, i)
				continue
			}
			fmt.Printf("%s bg.bg[%d]=%p %+v\n", str, i, v, *v)
		}
		return 0
	})
	luaRegister(l, "bgDraw", func(*lua.LState) int {
		bg, ok := toUserData(l, 1).(*BGDef)
		if !ok {
			userDataError(l, 1, bg)
		}
		layer := int32(0)
		var x, y, scl float32 = 0, 0, 1
		if !nilArg(l, 2) {
			if numArg(l, 2) == 1 {
				layer = 1
			} else {
				layer = 0
			}
		}
		if !nilArg(l, 3) {
			x = float32(numArg(l, 3))
		}
		if !nilArg(l, 4) {
			y = float32(numArg(l, 4))
		}
		if !nilArg(l, 5) {
			scl = float32(numArg(l, 5))
		}
		bg.step()
		// Keep a pointer to the live BGDef for deferred drawing.
		bgLocal := bg
		layerLocal := layer
		xLocal, yLocal, sclLocal := x, y, scl
		sys.luaQueueLayerDraw(int(layerLocal), func() {
			bgLocal.Draw(layerLocal, xLocal, yLocal, sclLocal)
		})
		return 0
	})
	luaRegister(l, "bgNew", func(*lua.LState) int {
		s, ok := toUserData(l, 1).(*Sff)
		if !ok {
			userDataError(l, 1, s)
		}
		model, ok := toUserData(l, 4).(*Model)
		var defaultlayer int32
		if !nilArg(l, 5) {
			defaultlayer = int32(numArg(l, 5))
		}
		bg, err := loadBGDef(s, model, strArg(l, 2), strArg(l, 3), defaultlayer)
		if err != nil {
			l.RaiseError("\nCan't load %v (%v): %v\n", strArg(l, 3), strArg(l, 2), err.Error())
		}
		l.Push(newUserData(l, bg))
		return 1
	})
	luaRegister(l, "bgReset", func(*lua.LState) int {
		bg, ok := toUserData(l, 1).(*BGDef)
		if !ok {
			userDataError(l, 1, bg)
		}
		bg.Reset()
		return 0
	})
	luaRegister(l, "changeAnim", func(l *lua.LState) int {
		an := int32(numArg(l, 1))
		c := sys.chars[sys.debugWC.playerNo]
		if c[0].selfAnimExist(BytecodeInt(an)) == BytecodeBool(true) {
			ffx := false
			if !nilArg(l, 3) {
				ffx = boolArg(l, 3)
			}
			prefix := ""
			if ffx {
				prefix = "f"
			}
			c[0].changeAnim(an, c[0].playerNo, -1, prefix)
			if !nilArg(l, 2) {
				c[0].setAnimElem(int32(numArg(l, 2)), 0)
			}
			l.Push(lua.LBool(true))
			return 1
		}
		l.Push(lua.LBool(false))
		return 1
	})
	luaRegister(l, "changeState", func(l *lua.LState) int {
		st := int32(numArg(l, 1))
		c := sys.chars[sys.debugWC.playerNo]
		if st == -1 {
			for _, ch := range c {
				ch.setSCF(SCF_disabled, true)
			}
		} else if c[0].selfStatenoExist(BytecodeInt(st)) == BytecodeBool(true) {
			for _, ch := range c {
				if ch.scf(SCF_disabled) {
					ch.setSCF(SCF_disabled, false)
				}
			}
			c[0].changeState(st, -1, -1, "")
			l.Push(lua.LBool(true))
			return 1
		}
		l.Push(lua.LBool(false))
		return 1
	})
	luaRegister(l, "clear", func(*lua.LState) int {
		for _, p := range sys.chars {
			for _, c := range p {
				//for i := range c.clipboardText {
				//	c.clipboardText[i] = nil
				//}
				c.clipboardText = nil
			}
		}
		return 0
	})
	luaRegister(l, "clearAllSound", func(l *lua.LState) int {
		sys.clearAllSound()
		return 0
	})
	luaRegister(l, "clearColor", func(l *lua.LState) int {
		alpha := int32(255)
		if !nilArg(l, 4) {
			alpha = int32(numArg(l, 4))
		}
		col := uint32(int32(numArg(l, 3))&0xff | int32(numArg(l, 2))&0xff<<8 | int32(numArg(l, 1))&0xff<<16)
		src := alpha
		dst := 255 - alpha
		colLocal := col
		srcLocal, dstLocal := src, dst
		sys.luaQueuePreDraw(func() {
			FillRect(sys.scrrect, colLocal, [2]int32{srcLocal, dstLocal}, nil)
		})
		return 0
	})
	luaRegister(l, "clearConsole", func(*lua.LState) int {
		sys.consoleText = nil
		return 0
	})
	luaRegister(l, "clearSelected", func(l *lua.LState) int {
		sys.sel.ClearSelected()
		return 0
	})
	luaRegister(l, "commandAdd", func(l *lua.LState) int {
		name := strArg(l, 1)
		cmdstr := strArg(l, 2)
		dcl := (*CommandList)(nil)
		for _, cl := range sys.commandLists {
			if cl != nil {
				dcl = cl
				break
			}
		}
		if dcl == nil {
			dcl = NewCommandList(nil)
		}
		time := dcl.DefaultTime
		buftime := dcl.DefaultBufferTime
		bufferHitpause := dcl.DefaultBufferHitpause
		bufferPauseend := dcl.DefaultBufferPauseEnd
		steptime := dcl.DefaultStepTime
		if !nilArg(l, 3) {
			time = int32(numArg(l, 3))
		}
		if !nilArg(l, 4) {
			buftime = Max(1, int32(numArg(l, 4)))
		}
		if !nilArg(l, 5) {
			bufferHitpause = boolArg(l, 5)
		}
		if !nilArg(l, 6) {
			bufferPauseend = boolArg(l, 6)
		}
		if !nilArg(l, 7) {
			steptime = int32(numArg(l, 7))
		}
		spec := CommandSpec{
			Cmd:            cmdstr,
			Time:           time,
			BufTime:        buftime,
			BufferHitpause: bufferHitpause,
			BufferPauseend: bufferPauseend,
			StepTime:       steptime,
		}
		if err := sys.uiRegisterCommand(name, spec); err != nil {
			l.RaiseError("%v", err)
		}
		return 0
	})
	luaRegister(l, "commandBufReset", func(l *lua.LState) int {
		if nilArg(l, 1) {
			for _, cl := range sys.commandLists {
				if cl == nil {
					continue
				}
				cl.BufReset()
			}
			return 0
		}
		pn := int(numArg(l, 1))
		if pn >= 1 && pn <= len(sys.commandLists) && sys.commandLists[pn-1] != nil {
			sys.commandLists[pn-1].BufReset()
		}
		return 0
	})
	luaRegister(l, "commandDebug", func(*lua.LState) int {
		pn := int(numArg(l, 1))
		if pn < 1 || pn > len(sys.commandLists) || sys.commandLists[pn-1] == nil {
			return 0
		}
		cl := sys.commandLists[pn-1]
		str := ""
		if !nilArg(l, 2) {
			str = strArg(l, 2)
		}
		var buf *InputBuffer
		if cl.Buffer != nil {
			buf = cl.Buffer
		}
		fmt.Printf("%s *CommandList=%p Names=%d Groups=%d Buffer=%p\n",
			str, cl, len(cl.Names), len(cl.Commands), buf)
		for name, idx := range cl.Names {
			if idx < 0 || idx >= len(cl.Commands) {
				fmt.Printf("%s  %q idx=%d (out of range)\n", str, name, idx)
				continue
			}
			fmt.Printf("%s  %q idx=%d variants=%d\n", str, name, idx, len(cl.Commands[idx]))
			for j := range cl.Commands[idx] {
				c := &cl.Commands[idx][j]
				fmt.Printf("%s    %d: time=%d buftime=%d steptime=%d hitpause=%v pauseend=%v shared=%v autogreater=%v\n",
					str, j,
					c.maxtime, c.maxbuftime, c.maxsteptime,
					c.buffer_hitpause, c.buffer_pauseend, c.buffer_shared,
					c.autogreater,
				)
			}
		}
		if buf != nil {
			fmt.Printf("%s *Buffer=%p %+v\n", str, buf, *buf)
		} else {
			fmt.Printf("%s *Buffer=nil\n", str)
		}
		return 0
	})
	luaRegister(l, "commandGetState", func(l *lua.LState) int {
		pn := int(numArg(l, 1))
		if pn < 1 || pn > len(sys.commandLists) || sys.commandLists[pn-1] == nil {
			l.Push(lua.LBool(false))
			return 1 // Attempt to fix a rare registry overflow error while the window is unfocused
		}
		l.Push(lua.LBool(sys.commandLists[pn-1].GetState(strArg(l, 2))))
		return 1
	})
	luaRegister(l, "computeRanking", func(l *lua.LState) int {
		mode := strArg(l, 1)
		cleared, place, nameEntry := computeAndSaveRanking(mode)
		l.Push(lua.LBool(cleared))
		l.Push(lua.LNumber(place))
		l.Push(lua.LBool(nameEntry))
		return 3
	})
	luaRegister(l, "connected", func(*lua.LState) int {
		l.Push(lua.LBool(sys.netConnection != nil && sys.netConnection.IsConnected())) // No need to check rollback here as this deals with the main menu connection
		return 1
	})
	luaRegister(l, "continued", func(*lua.LState) int {
		l.Push(lua.LBool(sys.continueFlg))
		return 1
	})
	luaRegister(l, "endMatch", func(*lua.LState) int {
		sys.fightScreen.round.fadeOut.init(sys.fightScreen.round.fadeOut, false)
		sys.uiResetTokenGuard()
		sys.endMatch = true
		return 0
	})
	luaRegister(l, "enterNetPlay", func(*lua.LState) int {
		if sys.netConnection != nil {
			l.RaiseError("\nConnection already established.\n")
		}
		sys.sessionWarning = ""
		sys.chars = [len(sys.chars)][]*Char{}
		sys.netConnection = NewNetConnection()

		//Rollback only
		if sys.cfg.Netplay.RollbackNetcode {
			rs := NewRollbackSession(sys.cfg.Netplay.Rollback)
			sys.rollback.session = &rs
		}

		if host := strArg(l, 1); host != "" {
			//Rollback only
			if sys.cfg.Netplay.RollbackNetcode {
				sys.rollback.session.host = host
			}

			sys.netConnection.Connect(host, sys.cfg.Netplay.ListenPort)
		} else {
			if err := sys.netConnection.Accept(sys.cfg.Netplay.ListenPort); err != nil {
				l.RaiseError("%v", err)
			}
		}

		return 0
	})
	luaRegister(l, "enterReplay", func(*lua.LState) int {
		sys.sessionWarning = ""
		sys.chars = [len(sys.chars)][]*Char{}
		sys.replayFile = OpenReplayFile(strArg(l, 1))
		if sys.replayFile != nil {
			if err := sys.beginReplaySession(sys.replayFile); err != nil {
				if sys.sessionWarning != "" {
					sys.replayFile.Close()
					sys.replayFile = nil
					l.Push(lua.LBool(false))
					return 1
				}
				sys.replayFile.Close()
				sys.replayFile = nil
				l.RaiseError("%v", err)
			}
			sys.sessionSetups = sys.replayFile.setups
		}
		l.Push(lua.LBool(sys.replayFile != nil))
		return 1
	})
	luaRegister(l, "esc", func(l *lua.LState) int {
		if !nilArg(l, 1) {
			sys.esc = boolArg(l, 1)
			if !sys.esc && sys.synchronizedInput() && sys.motif.me.active {
				channel := sys.uiControllerKey(sys.menuPlayer - 1)
				if channel >= 0 && channel < len(sys.menuChannels) {
					sys.menuChannels[channel].escapeTaken = true
				}
			}
		}
		if sys.esc && nilArg(l, 1) {
			sys.noteKeyboardGlyphInput("ESCAPE")
		}
		pressed := sys.esc
		if sys.synchronizedInput() && sys.motif.me.active {
			channel := sys.uiControllerKey(sys.menuPlayer - 1)
			if channel >= 0 && channel < len(sys.menuChannels) {
				menu := &sys.menuChannels[channel]
				pressed = pressed || menu.escape == 1 && !menu.escapeTaken
			}
		}
		l.Push(lua.LBool(pressed))
		return 1
	})
	luaRegister(l, "exitNetPlay", func(*lua.LState) int {
		waiting := sys.netConnection != nil && sys.netConnection.st.Load() == NS_Stop
		err := sys.endSyncSessionOverride()
		if sys.rollback.session != nil {
			sys.rollback.session.Close()
			sys.rollback.session = nil
		}
		if sys.rollback.netConnection != nil {
			sys.rollback.netConnection.end()
			sys.rollback.netConnection = nil
		}
		if sys.netConnection != nil {
			sys.netConnection.end()
			sys.netConnection = nil
		}
		if waiting {
			// Block only devices still pressing a menu control, so the cancel press
			// isn't read again by the menu. Idle devices (resting sticks) keep working.
			for _, device := range sys.inputs.Devices {
				if !sys.deviceFrame(device).idle() {
					sys.blockDevice(device)
				}
			}
			sys.keyInput = KeyUnknown
			sys.esc, sys.escPending = false, false
		}
		// Return to local menu input after closing the session.
		if !sys.netplay() {
			sys.resetInputForMenus()
		}
		if err != nil {
			l.RaiseError("%v", err)
		}
		return 0
	})
	luaRegister(l, "exitReplay", func(*lua.LState) int {
		err := sys.endSyncSessionOverride()
		sys.sessionSetups = nil
		if sys.replayFile != nil {
			sys.replayFile.Close()
			sys.replayFile = nil
		}
		if !sys.netplay() {
			sys.resetInputForMenus()
		}
		if err != nil {
			l.RaiseError("%v", err)
		}
		return 0
	})
	luaRegister(l, "fadeActive", func(*lua.LState) int {
		l.Push(lua.LBool(sys.motif.fadeOut.isFading() || sys.motif.fadeIn.isFading()))
		return 1
	})
	luaRegister(l, "fadeInInit", func(*lua.LState) int {
		f, ok := toUserData(l, 1).(*Fade)
		if !ok {
			userDataError(l, 1, f)
		}
		sys.motif.fadeOut.reset()
		duration := f.init(sys.motif.fadeIn, true)
		l.Push(lua.LNumber(duration))
		return 1
	})
	luaRegister(l, "fadeNew", func(*lua.LState) int {
		f := newFade()

		// if no table return the Fade as is
		if !nilArg(l, 1) {
			// from here apply parameters by key-value
			tableArg(l, 1).ForEach(func(key, value lua.LValue) {
				switch k := key.(type) {
				case lua.LString:
					switch strings.ToLower(string(k)) {
					case "time":
						f.time = int32(lua.LVAsNumber(value))
					case "color":
						var s [3]int32
						switch v := value.(type) {
						case *lua.LTable:
							v.ForEach(func(key2, value2 lua.LValue) {
								s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
							})
						}
						f.col[0] = s[0] & 0xff
						f.col[1] = s[1] & 0xff
						f.col[2] = s[2] & 0xff
					case "anim":
						// if I can't convert to *Anim, that's okay, just leave it nil
						if ud, ok := value.(*lua.LUserData); ok {
							if anim, ok := ud.Value.(*Anim); ok {
								f.animData = anim
							}
						}
					case "sound":
						var s [2]int32
						switch v := value.(type) {
						case *lua.LTable:
							v.ForEach(func(key2, value2 lua.LValue) {
								s[int(lua.LVAsNumber(key2))-1] = int32(lua.LVAsNumber(value2))
							})
						}
						f.snd[0] = s[0]
						f.snd[1] = s[1]
					default:
						l.RaiseError("\nInvalid table key: %v\n", k)
					}
				default:
					l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", key))
				}
			})
		}

		l.Push(newUserData(l, f))
		return 1
	})
	luaRegister(l, "fadeOutInit", func(*lua.LState) int {
		f, ok := toUserData(l, 1).(*Fade)
		if !ok {
			userDataError(l, 1, f)
		}
		sys.motif.fadeIn.reset()
		f.init(sys.motif.fadeOut, false)
		return 0
	})
	luaRegister(l, "fadeSkip", func(*lua.LState) int {
		sys.motif.fadeIn.reset()
		sys.motif.fadeOut.reset()
		return 0
	})
	luaRegister(l, "fileExists", func(l *lua.LState) int {
		path := strArg(l, 1)
		l.Push(lua.LBool(FileExist(path) != ""))
		return 1
	})
	luaRegister(l, "findEntityByName", func(*lua.LState) int {
		if !sys.debugModeAllowed() {
			return 0
		}

		text := strings.ToLower(strArg(l, 1))
		nameLower := ""

		pn := sys.debugRef[0]
		hn := sys.debugRef[1]
		pnStart := pn
		hnStart := hn + 1

		found := false

		// Don't let these loops fool you, this is still iterating
		// over n entities.
		for i := pnStart; i < len(sys.chars) && !found; i++ {
			if !sys.debugDisplay {
				for j := 0; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && (j == 0 || !sys.chars[i][j].csf(CSF_destroy)) {
						nameLower = strings.ToLower(sys.chars[i][j].name)
						if strings.Contains(nameLower, text) {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							sys.debugDisplay = true
							break
						}
					}
				}
			} else {
				for j := hnStart; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && !sys.chars[i][j].csf(CSF_destroy) {
						nameLower = strings.ToLower(sys.chars[i][j].name)
						if strings.Contains(nameLower, text) {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							break
						}
					}
				}
				// gotta reset after one full iteration
				hnStart = 0
			}
		}

		// Come back around if we haven't found it and we're not starting from 0
		if (pnStart > 0 || hnStart > 0) && !found {
			for i := 0; i < len(sys.chars) && !found; i++ {
				for j := 0; j < len(sys.chars[i]); j++ {
					nameLower = strings.ToLower(sys.chars[i][j].name)
					if strings.Contains(nameLower, text) {
						sys.debugRef[0] = i
						sys.debugRef[1] = j
						found = true
						break
					}
				}
			}
		}

		if !found {
			l.RaiseError("Could not find an entity matching \"%s\"", text)
		}

		return 0
	})
	luaRegister(l, "findEntityByPlayerId", func(*lua.LState) int {
		if !sys.debugModeAllowed() {
			return 0
		}

		pid := int32(numArg(l, 1))

		pn := sys.debugRef[0]
		hn := sys.debugRef[1]
		pnStart := pn
		hnStart := hn + 1

		found := false

		// Don't let these loops fool you, this is still iterating
		// over n entities.
		for i := pnStart; i < len(sys.chars) && !found; i++ {
			if !sys.debugDisplay {
				for j := 0; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && (j == 0 || !sys.chars[i][j].csf(CSF_destroy)) {
						if sys.chars[i][j].id == pid {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							sys.debugDisplay = true
							break
						}
					}
				}
			} else {
				for j := hnStart; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && (j == 0 || !sys.chars[i][j].csf(CSF_destroy)) {
						if sys.chars[i][j].id == pid {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							break
						}
					}
				}
				// gotta reset after one full iteration
				hnStart = 0
			}
		}

		// Come back around if we haven't found it and we're not starting from 0
		if (pnStart > 0 || hnStart > 0) && !found {
			for i := 0; i < len(sys.chars) && !found; i++ {
				for j := 0; j < len(sys.chars[i]); j++ {
					if sys.chars[i][j].id == pid {
						sys.debugRef[0] = i
						sys.debugRef[1] = j
						found = true
						break
					}
				}
			}
		}

		if !found {
			l.RaiseError("Could not find an entity matching player ID %d", pid)
		}

		return 0
	})
	luaRegister(l, "findHelperById", func(*lua.LState) int {
		if !sys.debugModeAllowed() {
			return 0
		}

		hid := int32(numArg(l, 1))

		pn := sys.debugRef[0]
		hn := sys.debugRef[1]
		pnStart := pn
		hnStart := hn + 1

		found := false

		// Don't let these loops fool you, this is still iterating over n entities.
		for i := pnStart; i < len(sys.chars) && !found; i++ {
			if !sys.debugDisplay {
				for j := 1; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && (j == 0 || !sys.chars[i][j].csf(CSF_destroy)) {
						if sys.chars[i][j].helperId == hid {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							sys.debugDisplay = true
							break
						}
					}
				}
			} else {
				for j := hnStart; j < len(sys.chars[i]) && !found; j++ {
					if sys.chars[i][j] != nil && (j == 0 || !sys.chars[i][j].csf(CSF_destroy)) {
						if sys.chars[i][j].helperId == hid {
							sys.debugRef[0] = i
							sys.debugRef[1] = j
							found = true
							break
						}
					}
				}
				// gotta reset after one full iteration
				hnStart = 0
			}
		}

		// Come back around if we haven't found it and we're not starting from 0
		if (pnStart > 0 || hnStart > 0) && !found {
			for i := 0; i < len(sys.chars) && !found; i++ {
				for j := 1; j < len(sys.chars[i]); j++ {
					if sys.chars[i][j].helperId == hid {
						sys.debugRef[0] = i
						sys.debugRef[1] = j
						found = true
						break
					}
				}
			}
		}

		if !found {
			l.RaiseError("Could not find any helpers matching helper ID %d", hid)
		}

		return 0
	})
	luaRegister(l, "fontGetDef", func(l *lua.LState) int {
		fnt, ok := toUserData(l, 1).(*Fnt)
		if !ok {
			userDataError(l, 1, fnt)
		}
		tbl := l.NewTable()
		tbl.RawSetString("Type", lua.LString(fnt.Type))
		subt := l.NewTable()
		subt.Append(lua.LNumber(fnt.Size[0]))
		subt.Append(lua.LNumber(fnt.Size[1]))
		tbl.RawSetString("Size", subt)
		subt = l.NewTable()
		subt.Append(lua.LNumber(fnt.Spacing[0]))
		subt.Append(lua.LNumber(fnt.Spacing[1]))
		tbl.RawSetString("Spacing", subt)
		subt = l.NewTable()
		subt.Append(lua.LNumber(fnt.offset[0]))
		subt.Append(lua.LNumber(fnt.offset[1]))
		tbl.RawSetString("offset", subt)
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "fontNew", func(l *lua.LState) int {
		var height int32 = -1
		if !nilArg(l, 2) {
			height = int32(numArg(l, 2))
		}
		filename := SearchFile(strArg(l, 1), []string{sys.motif.Def, "", "data/"}, "font/")
		fnt, err := loadFnt(filename, height)
		if err != nil {
			LogMessage("Failed to load %v (screenpack font): %v", filename, err)
			fnt = newFnt()
		}
		l.Push(newUserData(l, fnt))
		return 1
	})
	luaRegister(l, "frameStep", func(*lua.LState) int {
		sys.frameStepFlag = true
		return 0
	})
	luaRegister(l, "game", func(l *lua.LState) int {
		defer func() {
			sys.textInput.finish(false)
			if sys.loader.state == LS_Loading {
				sys.loader.reset()
			}
		}()
		sys.keyInput = KeyUnknown
		sys.luaDiscardDrawQueue()
		sys.gameRunning = true
		sys.escPending = false
		sys.motif.openScreen("fight", nil, nil)
		sys.motif.fadeIn.reset()
		sys.motif.fadeOut.reset()
		sys.endMatch = false

		// Synchronize timing to prevent speed fluctuations when changing FPS (entering matches)
		sys.resetFrameTime()

		load := func(allowRetry bool) error {
			sys.loader.runTread()
			// Nothing is drawn while waiting here, so frames can spend more time on uploads
			sys.loadingBlank = true
			defer func() { sys.loadingBlank = false }()
			for sys.loader.state != LS_Complete {
				if sys.loader.state == LS_Error {
					// Let users fix the file and retry without exiting Ikemen
					// Not in netplay (would desync) or for TurnsLoading background preloads
					if allowRetry && sys.cfg.Debug.RetryLoadOnError && sys.loader.err != nil && !sys.netplay() && !sys.turnsPreloadActive() &&
						ShowRetryDialog(retryLoadMessage(sys.loader.err)) {
						sys.loader.retryAfterError()
						sys.loader.runTread()
						continue
					}
					return sys.loader.err
				} else if sys.loader.state == LS_Cancel {
					return nil
				}
				sys.await(sys.gameRenderSpeed(), true)
			}
			// Frames run only part of the queued uploads, so finish them before the match starts
			sys.runMainThreadTask()
			// Also gives the memory of the previous match's characters and stage back to the system
			debug.FreeOSMemory()
			return nil
		}

		for {
			if sys.gameEnd {
				l.Push(lua.LNumber(-1))
				return 1
			}
			winp := int32(0)
			sys.debugRef = [2]int{}
			sys.roundsExisted = [2]int32{}
			//sys.matchWins = [2]int32{} // Now set directly by Lua so we don't need to reset it
			sys.scoreRounds = [][2]float32{}

			// Reset lifebars
			for i := range sys.fightScreen.winIcons {
				sys.fightScreen.winIcons[i].clear()
			}

			sys.draws = 0
			sys.statsLog.startMatch()

			// Anonymous function to perform gameplay
			fight := func() (int32, error) {
				// Reset character list
				if sys.roundNo == 1 {
					sys.charList.clear()
				}

				// Load characters and stage
				if err := load(true); err != nil {
					return -1, err
				}
				if sys.loader.state == LS_Cancel {
					return -1, nil
				}

				// Build Turns teammate portraits after loading, when Lua order selection is complete.
				if sys.roundNo == 1 {
					for side, tm := range sys.tmode {
						if tm != TM_Turns {
							continue
						}
						sys.selMutex.RLock()
						teamSel := make([][2]int, len(sys.sel.selected[side]))
						copy(teamSel, sys.sel.selected[side])
						sys.selMutex.RUnlock()
						if len(teamSel) == 0 ||
							side >= len(sys.fightScreen.faces[TM_Turns]) ||
							sys.fightScreen.faces[TM_Turns][side] == nil ||
							sys.fightScreen.names[TM_Turns][side] == nil {
							continue
						}
						teamChars := make([]int, len(teamSel))
						for i := range teamSel {
							teamChars[i] = teamSel[i][0]
						}
						sys.loader.prepareTurnsFaces(side, sys.fightScreen.faces[TM_Turns][side],
							sys.fightScreen.names[TM_Turns][side], teamChars, teamSel)
					}
				}

				// Apply fight/stage aspect only after loading is complete
				sys.setGameAspect()

				// Assign round start player ID's
				sys.initPlayerID()

				for i, c := range sys.chars {
					if len(c) > 0 {
						// Add or replace in charList
						if sys.roundNo == 1 {
							sys.charList.add(c[0])
						} else if c[0].roundsExisted() == 0 {
							// BG-loaded Turns switching updates CharList inside activateNextTurnsFighters().
							if !(sys.cfg.Config.TurnsLoading && sys.tmode[i&1] == TM_Turns) {
								// Wipe the outgoing root and its helpers from CharList, then add the incoming root
								// This is safer than the old replace()
								sys.removePlayerFromCharList(i)
								sys.charList.add(c[0])
							}
						}

						// Load palettes if character is just joining the match
						if c[0].roundsExisted() == 0 {
							c[0].loadPalettes()
						}

						// Copy each other's command lists
						for j, cj := range sys.chars {
							if i != j && len(cj) > 0 {
								if len(cj[0].cmd) == 0 {
									cj[0].cmd = make([]CommandList, len(sys.chars))
								}
								cj[0].cmd[i].CopyList(c[0].cmd[i])
							}
						}
					}
				}

				// Verify CharList still matches sys.chars after the previous block
				sys.charList.audit()

				// If first round
				if sys.roundNo == 1 {
					// Update wins, reset stage
					sys.endMatch = false
					sys.teamLeader = [2]int{0, 1}
					sys.stage.reset()

					// Adjust matchWins for Turns mode
					// Let's trust that Lua already set this up correctly
					//for i := 0; i < 2; i++ {
					//	if sys.tmode[i] == TM_Turns {
					//		sys.matchWins[i^1] = sys.numTurns[i]
					//	}
					//}
				}

				// Winning player index
				// -1 on quit, -2 on restarting match
				winp := int32(0)

				// Match loop
				if sys.runMatch() {
					// Match is restarting
					for _, reload := range sys.reloadCharSlot {
						if reload {
							sys.releaseReloadingCharFx()
							break
						}
					}
					for i, reload := range sys.reloadCharSlot {
						if !reload {
							continue
						}
						// Drop sprites and sounds so that the cache systems won't reuse them
						if !sys.cfg.Debug.KeepSpritesOnReload {
							sys.cgi[i].sff = nil
						}
						sys.cgi[i].snd = nil
						sys.cgi[i].customShaders = nil
						if sys.reloadPreserveVars[i] {
							sys.saveCharVars(i)
						}
						sys.chars[i] = []*Char{}
						sys.reloadCharSlot[i] = false
					}
					if sys.reloadStageFlg {
						sys.stage = nil
					}
					if sys.reloadFightScreenFlg {
						if err := sys.fightScreen.reload(); err != nil {
							l.RaiseError("%v", err)
						}
					}
					sys.loaderReset()
					sys.aiLevel = sys.matchBackup.aiLevel
					winp = -2
				} else if sys.esc {
					// Match was quit in netplay or quick vs command line
					winp = -1
				} else {
					// Determine winner
					w1 := sys.wins[0] >= sys.matchWins[0]
					w2 := sys.wins[1] >= sys.matchWins[1]
					if w1 != w2 {
						winp = Btoi(w1) + Btoi(w2)*2
					}
				}
				return winp, nil
			}

			// Reset net inputs
			if sys.netConnection != nil {
				sys.netConnection.Stop()
			}

			// Defer synchronizing with external inputs on return
			defer sys.synchronize()

			// Loop calling gameplay until match ends
			// Will repeat on turns mode character change and hard reset
			for {
				var err error

				// Call gameplay anonymous function
				if winp, err = fight(); err != nil {
					l.RaiseError("%v", err)
				}
				// Hard reset: discard all stats from the abandoned attempt.
				if winp == -2 {
					sys.statsLog.discardCurrentMatch()
				}
				// If a team won, and not going to the next character in turns mode, break
				if winp < 0 ||
					(sys.tmode[0] != TM_Turns && sys.tmode[1] != TM_Turns) ||
					sys.wins[0] >= sys.matchWins[0] ||
					sys.wins[1] >= sys.matchWins[1] ||
					sys.gameEnd ||
					sys.endMatch {
					break
				}

				// Reset roundsExisted to 0 if the losing side is on turns mode
				for i := 0; i < 2; i++ {
					if sys.tmode[i] == TM_Turns && sys.effectiveLoss[i] {
						sys.roundsExisted[i] = 0
						// Increment number of lifebar KO portraits to render
						sys.fightScreen.faces[TM_Turns][i].numko++
						sys.fightScreen.names[TM_Turns][i].numko++
					}
				}

				if sys.cfg.Config.TurnsLoading {
					// The next Turns member is loaded in the background during the previous round.
					// If the round ended before that load finished, wait here before promotion.
					if sys.loader.state != LS_NotYet && sys.loader.state != LS_Complete {
						if err := load(false); err != nil { // Never retry loading
							l.RaiseError("%v", err)
						}
					}
					// Frames run only part of the queued uploads, so finish the incoming member's textures first
					sys.runMainThreadTask()
					sys.activateNextTurnsFighters()
				} else {
					// Legacy Turns behavior: reload the next fighter between rounds.
					sys.loader.reset()
				}
			}

			// Netplay peers must all use the preloaded opponent or all load it later, so start it if needed
			if winp == 1 && sys.netplay() && sys.nextMatchChar < 0 {
				if sys.loader.state == LS_Loading && load(false) != nil {
					sys.loader.reset()
				}
				sys.startNextMatchPreload()
			}
			// Let the next opponent finish loading instead of cancelling it
			if winp == 1 && sys.nextMatchChar >= 0 && sys.loader.state == LS_Loading && load(false) != nil {
				sys.loader.reset()
			}

			// If not restarting match
			if winp != -2 {
				sys.esc = false
				sys.escPending = false
				sys.keyInput = KeyUnknown
				if sys.gameMode == "challenger" {
					sys.statsLog.discardCurrentMatch()
				} else {
					sys.statsLog.finalizeMatch()
				}
				// Cleanup
				sys.timerStart = 0
				sys.timerRounds = []int32{}
				sys.scoreStart = [2]float32{}
				//sys.scoreRounds = [][2]float32{}
				sys.timerCount = []int32{}
				sys.sel.cdefOverwrite = make(map[int]string)
				sys.sel.palOverwrite = make(map[int]int)
				sys.sel.sdefOverwrite = ""
				for i := range sys.reloadPreserveVars {
					sys.reloadPreserveVars[i] = false
				}
				if sys.playBgmFlg {
					sys.bgm.Stop()
					sys.playBgmFlg = false
				}
				sys.matchStoryboards.destroy()
				sys.clearMatchSound()
				sys.allPalFX = newPalFX()
				sys.bgPalFX = newPalFX()
				sys.resetGblEffect()
				sys.dialogueForce = 0
				sys.dialogueHideBars = false
				sys.noCharSoundFlg = false
				sys.postMatchFlg = false
				sys.preMatchTime += sys.matchTime
				sys.matchTime = 0
				sys.consoleText = []string{}
				sys.stageLoopNo = 0
				sys.paused = false
				// A match can end before its pause menu finishes closing.
				sys.menuPlayer = 0
				if sys.motif.me.active {
					sys.motif.me.reset(&sys.motif)
				}
				sys.uiFrameCounter++
				sys.gameRunning = false
				sys.clearSpriteData()
				sys.motif.fadeIn.reset()
				sys.motif.fadeOut.reset()
				sys.luaDiscardDrawQueue()
				//if !sys.skipMotifScaling() {
				sys.setGameSize(sys.scrrect[2], sys.scrrect[3])
				//}
				l.Push(lua.LNumber(winp))
				l.Push(lua.LNumber(sys.motif.ch.controllerNo + 1))
				return 2
			}
		}
	})
	luaRegister(l, "gameOptionDefault", func(l *lua.LState) int {
		path := strings.SplitN(strArg(l, 1), ".", 2)
		if len(path) != 2 {
			return 0
		}
		section, err := sys.cfg.DefaultOnlyIni.GetSection(path[0])
		if err != nil {
			return 0
		}
		key, err := section.GetKey(path[1])
		if err != nil {
			return 0
		}
		value := key.Value()
		// The shipped value names the desktop renderer.
		if strings.EqualFold(strArg(l, 1), "Video.RenderMode") {
			value = supportedRenderMode(value)
		}
		l.Push(lua.LString(value))
		return 1
	})
	luaRegister(l, "gameRunning", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.gameRunning))
		return 1
	})
	luaRegister(l, "getAction", func(l *lua.LState) int {
		tokens := actionTokens(l)
		for _, pn := range actionPlayers(l) {
			if sys.menuAction(tokens, pn) {
				l.Push(lua.LTrue)
				return 1
			}
		}
		l.Push(lua.LFalse)
		return 1
	})
	luaRegister(l, "getActionTime", func(l *lua.LState) int {
		tokens := actionTokens(l)
		players := actionPlayers(l)
		if device := sys.inputs.device(sys.menuFocus); device != nil && len(players) == 1 && players[0] == -1 && !sys.synchronizedInput() {
			l.Push(lua.LNumber(sys.deviceActionTime(device, tokens)))
			return 1
		}
		for _, pn := range players {
			slots := []int{pn}
			if pn == -1 && sys.menuPlayer > 0 {
				slots = []int{sys.menuPlayer - 1}
			} else if pn == -1 {
				slots = nil
				for i := range sys.commandLists {
					if sys.lastInputController < 0 || i == sys.lastInputController {
						slots = append(slots, i)
					}
				}
			}
			for _, slot := range slots {
				if t := sys.actionTime(tokens, slot); t > 0 {
					l.Push(lua.LNumber(t))
					return 1
				}
			}
		}
		l.Push(lua.LNumber(0))
		return 1
	})
	luaRegister(l, "getAnimElemCount", func(*lua.LState) int {
		l.Push(lua.LNumber(len(sys.debugWC.anim.frames)))
		return 1
	})
	luaRegister(l, "getAnimTimeSum", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.anim.curtime))
		return 1
	})
	luaRegister(l, "getCharAttachedInfo", func(*lua.LState) int {
		def := strArg(l, 1)
		idx := strings.Index(def, "/")
		if len(def) >= 4 && strings.ToLower(def[len(def)-4:]) == ".def" {
			if idx < 0 {
				return 0
			}
		} else if idx < 0 {
			def += "/" + def + ".def"
		} else {
			def += ".def"
		}
		if chk := FileExist(def); len(chk) != 0 {
			def = chk
		} else {
			if strings.ToLower(def[0:6]) != "chars/" && strings.ToLower(def[1:3]) != ":/" && (def[0] != '/' || idx > 0 && !strings.Contains(def[:idx], ":")) {
				def = "chars/" + def
			}
			if def = FileExist(def); len(def) == 0 {
				return 0
			}
		}
		str, err := LoadText(def)
		if err != nil {
			return 0
		}
		lines, i := SplitAndTrim(str, "\n"), 0
		info, files, name, sound := true, true, "", ""
		for i < len(lines) {
			var is IniSection
			is, name, _ = ReadIniSection(lines, &i)
			switch name {
			case "info":
				if info {
					info = false
					var ok bool
					if name, ok, _ = is.getText("displayname"); !ok {
						name, _, _ = is.getText("name")
					}
				}
			case "files":
				if files {
					files = false
					sound = is["sound"]
				}
			}
		}
		tbl := l.NewTable()
		tbl.RawSetString("name", lua.LString(name))
		tbl.RawSetString("def", lua.LString(def))
		tbl.RawSetString("sound", lua.LString(sound))
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "getCharFileName", func(*lua.LState) int {
		c := sys.sel.GetChar(int(numArg(l, 1)))
		l.Push(lua.LString(c.def))
		return 1
	})
	luaRegister(l, "getCharInfo", func(*lua.LState) int {
		c := sys.sel.GetChar(int(numArg(l, 1)))
		tbl := l.NewTable()
		tbl.RawSetString("name", lua.LString(c.name))
		tbl.RawSetString("author", lua.LString(c.author))
		tbl.RawSetString("def", lua.LString(c.def))
		tbl.RawSetString("sound", lua.LString(c.sound))
		tbl.RawSetString("intro", lua.LString(c.intro))
		tbl.RawSetString("ending", lua.LString(c.ending))
		tbl.RawSetString("arcadepath", lua.LString(c.arcadepath))
		tbl.RawSetString("localcoord", lua.LNumber(c.localcoord[0]))
		tbl.RawSetString("portraitscale", lua.LNumber(c.portraitscale))
		subt := l.NewTable()
		for k, v := range c.cns_scale {
			subt.RawSetInt(k+1, lua.LNumber(v))
		}
		tbl.RawSetString("cns_scale", subt)
		if len(c.portraits) > 0 {
			portraits := l.NewTable()
			for role, portrait := range c.portraits {
				data := l.NewTable()
				data.RawSetString("anim", toLValue(l, portrait.anim))
				data.RawSetString("spr", toLValue(l, portrait.spr))
				data.RawSetString("offset", toLValue(l, portrait.offset))
				data.RawSetString("scale", toLValue(l, portrait.scale))
				portraits.RawSetString(role, data)
			}
			tbl.RawSetString("select_portraits", portraits)
		}
		// palettes
		subt = l.NewTable()
		if len(c.pal) > 0 {
			for k, v := range c.pal {
				subt.RawSetInt(k+1, lua.LNumber(v))
			}
		} else {
			subt.RawSetInt(1, lua.LNumber(1))
		}
		tbl.RawSetString("pal", subt)
		portraitPal := int32(1)
		if len(c.pal) > 0 {
			portraitPal = c.pal[0]
			for _, slot := range c.pal_defaults {
				if slices.Contains(c.pal, slot) {
					portraitPal = slot
					break
				}
			}
		}
		tbl.RawSetString("portrait_pal", lua.LNumber(portraitPal))
		// default palettes
		subt = l.NewTable()
		var n int
		if len(c.pal_defaults) > 0 {
			for _, v := range c.pal_defaults {
				valid := v > 0 && int(v) <= len(c.pal)
				if c.sff != nil && len(c.sff.palList.selectableKeys) > 0 {
					valid = slices.Contains(c.pal, v)
				}
				if valid {
					n++
					subt.RawSetInt(n, lua.LNumber(v))
				}
			}
		}
		if n == 0 {
			subt.RawSetInt(1, lua.LNumber(1))
		}
		tbl.RawSetString("pal_defaults", subt)
		// palette keymap
		subt = l.NewTable()
		if len(c.pal_keymap) > 0 {
			for k, v := range c.pal_keymap {
				if int32(k+1) != v { // only actual remaps are relevant
					subt.RawSetInt(k+1, lua.LNumber(v))
				}
			}
		}
		tbl.RawSetString("pal_keymap", subt)
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "getCharName", func(*lua.LState) int {
		c := sys.sel.GetChar(int(numArg(l, 1)))
		l.Push(lua.LString(c.name))
		return 1
	})
	luaRegister(l, "getCharRandomPalette", func(*lua.LState) int {
		c := sys.sel.GetChar(int(numArg(l, 1)))
		if len(c.pal) > 0 {
			idx := int(RandI(0, int32(len(c.pal)-1)))
			l.Push(lua.LNumber(c.pal[idx]))
		} else {
			l.Push(lua.LNumber(1))
		}
		return 1
	})
	luaRegister(l, "getCharSelectParams", func(*lua.LState) int {
		c := sys.sel.GetChar(int(numArg(l, 1)))
		lv := toLValue(l, c.scp)
		lTable, ok := lv.(*lua.LTable)
		if !ok {
			l.RaiseError("Error: 'lv' is not a *lua.LTable")
			return 0
		}
		l.Push(lTable)
		return 1
	})
	luaRegister(l, "getClipboardString", func(*lua.LState) int {
		s := sys.window.GetClipboardString()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "getCommandLineFlags", func(*lua.LState) int {
		tbl := l.NewTable()
		for k, v := range sys.cmdFlags {
			tbl.RawSetString(k, lua.LString(v))
		}
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "getCommandLineValue", func(*lua.LState) int {
		if _, ok := sys.cmdFlags[strArg(l, 1)]; !ok {
			return 0
		}
		l.Push(lua.LString(sys.cmdFlags[strArg(l, 1)]))
		return 1
	})
	luaRegister(l, "getConsecutiveWins", func(l *lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		l.Push(lua.LNumber(sys.consecutiveWins[tn-1]))
		return 1
	})
	luaRegister(l, "getCredits", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.credits))
		return 1
	})
	luaRegister(l, "getDirectoryFiles", func(*lua.LState) int {
		dir := l.NewTable()
		filepath.Walk(strArg(l, 1), func(path string, info os.FileInfo, err error) error {
			dir.Append(lua.LString(path))
			return nil
		})
		l.Push(dir)
		return 1
	})
	luaRegister(l, "getFrameCount", func(l *lua.LState) int {
		l.Push(lua.LNumber(sys.frameCounter))
		return 1
	})
	luaRegister(l, "getGameFPS", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.gameFPS))
		return 1
	})
	luaRegister(l, "getGameParams", func(*lua.LState) int {
		lv := toLValue(l, sys.sel.gameParams)
		lTable, ok := lv.(*lua.LTable)
		if !ok {
			l.RaiseError("Error: 'lv' is not a *lua.LTable")
			return 0
		}
		l.Push(lTable)
		return 1
	})
	luaRegister(l, "getGameSpeed", func(*lua.LState) int {
		l.Push(lua.LNumber(100 * sys.gameLogicSpeed() / 60))
		return 1
	})
	luaRegister(l, "getGameStats", func(*lua.LState) int {
		l.Push(toLValue(l, sys.statsLog))
		return 1
	})
	luaRegister(l, "getGameStatsJson", func(l *lua.LState) int {
		s := GameStatsSnapshot{
			StatsLog:          sys.statsLog,
			ContinueFlg:       sys.continueFlg,
			PersistRoundCount: sys.persistRoundCount,
		}
		data, err := json.Marshal(s)
		if err != nil {
			l.RaiseError("getGameStatsJson: %v", err)
			return 0
		}
		l.Push(lua.LString(data))
		return 1
	})
	luaRegister(l, "getJoystickGUID", func(*lua.LState) int {
		l.Push(lua.LString(input.GetJoystickGUID(int(numArg(l, 1)))))
		return 1
	})
	luaRegister(l, "getJoystickName", func(*lua.LState) int {
		l.Push(lua.LString(input.GetJoystickName(int(numArg(l, 1)))))
		return 1
	})
	luaRegister(l, "getJoystickPresent", func(*lua.LState) int {
		l.Push(lua.LBool(input.IsJoystickPresent(int(numArg(l, 1)))))
		return 1
	})
	luaRegister(l, "getKey", func(*lua.LState) int {
		var s string
		if sys.keyInput != KeyUnknown {
			s = KeyToString(sys.keyInput)
		}
		if nilArg(l, 1) {
			sys.noteKeyboardGlyphInput(s)
			l.Push(lua.LString(s))
			//sys.keyInput = KeyUnknown
			return 1
		} else if strArg(l, 1) == "" {
			//sys.keyInput = KeyUnknown
			l.Push(lua.LBool(false))
			return 1
		}
		if s == strArg(l, 1) {
			sys.noteKeyboardGlyphInput(s)
		}
		l.Push(lua.LBool(s == strArg(l, 1)))
		return 1
	})
	luaRegister(l, "getLastInputController", func(l *lua.LState) int {
		if sys.lastInputController >= 0 {
			l.Push(lua.LNumber(sys.lastInputController + 1))
		} else {
			l.Push(lua.LNumber(-1))
		}
		return 1
	})
	luaRegister(l, "getMatchTime", func(*lua.LState) int {
		var ti int32
		for _, v := range sys.timerRounds {
			ti += v
		}
		l.Push(lua.LNumber(ti))
		return 1
	})
	luaRegister(l, "getMenuPlayer", func(l *lua.LState) int {
		l.Push(lua.LNumber(sys.menuPlayer))
		return 1
	})
	luaRegister(l, "getMovelist", func(*lua.LState) int {
		idx := int(sys.debugWC.movelist)
		if idx < 0 {
			idx = 0
		}
		pages, ok := sys.debugWC.gi().movelists[idx]
		if !ok {
			pages = sys.debugWC.gi().movelists[0]
		}
		page := 1
		if !nilArg(l, 1) {
			page = int(numArg(l, 1))
		}
		text := ""
		if page >= 1 && page <= len(pages) {
			text = pages[page-1]
		}
		l.Push(lua.LString(text))
		l.Push(lua.LNumber(len(pages)))
		return 2
	})
	luaRegister(l, "getRandom", func(l *lua.LState) int {
		l.Push(lua.LNumber(Random()))
		return 1
	})
	luaRegister(l, "getRemapInput", func(l *lua.LState) int {
		pn := int(numArg(l, 1))
		if pn < 1 || pn > len(sys.inputRemap) {
			l.RaiseError("\nInvalid player number: %v\n", pn)
		}
		l.Push(lua.LNumber(sys.inputRemap[pn-1] + 1))
		return 1
	})
	luaRegister(l, "getRoundTime", func(l *lua.LState) int {
		l.Push(lua.LNumber(sys.maxRoundTime))
		return 1
	})
	luaRegister(l, "getRuntimeOS", func(l *lua.LState) int {
		l.Push(lua.LString(runtime.GOOS))
		return 1
	})
	luaRegister(l, "getSelectNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.selectNo))
		return 1
	})
	luaRegister(l, "getSessionWarning", func(*lua.LState) int {
		l.Push(lua.LString(sys.popSessionWarning()))
		return 1
	})
	luaRegister(l, "getStageInfo", func(*lua.LState) int {
		c := sys.sel.GetStage(int(numArg(l, 1)))
		tbl := l.NewTable()
		tbl.RawSetString("name", lua.LString(c.name))
		tbl.RawSetString("def", lua.LString(c.def))
		tbl.RawSetString("localcoord", lua.LNumber(c.localcoord[0]))
		tbl.RawSetString("portraitscale", lua.LNumber(c.portraitscale))
		acTable := l.NewTable()
		for _, v := range c.attachedchardef {
			acTable.Append(lua.LString(v))
		}
		tbl.RawSetString("attachedchardef", acTable)
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "getStageNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.sel.selectedStageNo))
		return 1
	})
	luaRegister(l, "getStageSelectParams", func(*lua.LState) int {
		c := sys.sel.GetStage(int(numArg(l, 1)))
		lv := toLValue(l, c.ssp)
		lTable, ok := lv.(*lua.LTable)
		if !ok {
			l.RaiseError("Error: 'lv' is not a *lua.LTable")
			return 0
		}
		l.Push(lTable)
		return 1
	})
	luaRegister(l, "getStateOwnerId", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.stateOwner().id))
		return 1
	})
	luaRegister(l, "getStateOwnerName", func(*lua.LState) int {
		l.Push(lua.LString(sys.debugWC.stateOwner().name))
		return 1
	})
	luaRegister(l, "getStateOwnerPlayerNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.stateOwner().playerNo + 1))
		return 1
	})
	luaRegister(l, "getStoryboardScene", func(l *lua.LState) int {
		if sys.storyboard.active {
			l.Push(lua.LNumber(sys.storyboard.currentSceneIndex))
		} else {
			l.Push(lua.LNil)
		}
		return 1
	})
	luaRegister(l, "getTimestamp", func(*lua.LState) int {
		format := "2006-01-02 15:04:05.000"
		if !nilArg(l, 1) {
			format = strArg(l, 1)
		}
		l.Push(lua.LString(time.Now().Format(format)))
		return 1
	})
	luaRegister(l, "getWinnerTeam", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.winnerTeam()))
		return 1
	})
	luaRegister(l, "inputAutoAssign", func(l *lua.LState) int {
		ok, runSide := false, TS_Left
		if !sys.netplay() {
			ok, runSide = sys.assignAutomaticInputs(int(numArg(l, 1)),
				Max(1, int(numArg(l, 2))), Clamp(int(numArg(l, 3)), 1, MaxSimul), boolArg(l, 4))
		}
		l.Push(lua.LBool(ok))
		l.Push(lua.LNumber(runSide))
		return 2
	})
	luaRegister(l, "inputBegin", func(l *lua.LState) int {
		sys.inputs.ClaimLocked = true
		sys.inputs.sharedDevices = nil
		sys.inputs.Participants = make([]InputParticipant, MaxSimul*2)
		sys.applyParticipantsToSlots()
		l.Push(lua.LNumber(sys.inputs.MenuDevice))
		return 1
	})
	luaRegister(l, "inputClaim", func(l *lua.LState) int {
		device, side := int(numArg(l, 1)), TeamSide(numArg(l, 2))
		if side == TS_None {
			if i := sys.inputs.owner(device); i >= 0 {
				delete(sys.inputs.sharedDevices, i)
				sys.inputs.Participants[i] = InputParticipant{}
			}
			l.Push(lua.LTrue)
			return 1
		}
		if sys.keyboardConflict(device) {
			l.Push(lua.LFalse)
			return 1
		}
		_, err := sys.inputs.claim(device, side)
		l.Push(lua.LBool(err == nil))
		return 1
	})
	luaRegister(l, "inputCommit", func(l *lua.LState) int {
		sys.applyParticipantsToSlots()
		return 0
	})
	luaRegister(l, "inputCycleSetup", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		var order []string
		for _, id := range sys.inputCfg.setupOrder {
			if device != nil && sys.inputCfg.setups[id].keyboard == (device.Joy < 0) {
				order = append(order, id)
			}
		}
		changed := false
		if device != nil && len(order) > 1 {
			for i, id := range order {
				if id == device.Setup {
					step := 1
					if numArg(l, 2) < 0 {
						step = -1
					}
					changed = sys.setDeviceSetup(device.ID, order[(i+step+len(order))%len(order)])
					break
				}
			}
		}
		l.Push(lua.LBool(changed))
		return 1
	})
	luaRegister(l, "inputDeleteSetup", func(l *lua.LState) int {
		id := strArg(l, 1)
		setup := sys.inputCfg.setups[id]
		if setup == nil || !slices.ContainsFunc(sys.inputCfg.setupOrder, func(other string) bool {
			return other != id && sys.inputCfg.setups[other].keyboard == setup.keyboard
		}) {
			l.Push(lua.LFalse)
			return 1
		}
		sys.cfg.removeButtonSetup(id)
		sys.loadInputConfig(&sys.cfg)
		sys.clearCommandBuffers()
		l.Push(lua.LTrue)
		return 1
	})
	luaRegister(l, "inputDeviceAction", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		pressed := false
		for _, token := range actionTokens(l) {
			if sys.deviceActionTime(device, []string{token}) == 1 {
				pressed = true
				break
			}
		}
		// The device pressed last shows as active and gets the hints.
		if pressed {
			sys.noteGlyphInput(device.ID)
		}
		l.Push(lua.LBool(pressed))
		return 1
	})
	luaRegister(l, "inputDeviceActionTime", func(l *lua.LState) int {
		id := int(numArg(l, 1))
		action := actionTokens(l)
		var time int32
		for _, device := range sys.inputs.Devices {
			if id == 0 || device.ID == id {
				time = Max(time, sys.deviceActionTime(device, action))
			}
		}
		l.Push(lua.LNumber(time))
		return 1
	})
	luaRegister(l, "inputGetDevices", func(l *lua.LState) int {
		sys.pollDevices()
		out := l.NewTable()
		for _, device := range sys.inputs.Devices {
			owner := sys.inputs.owner(device.ID)
			if !device.Connected && owner < 0 {
				continue
			}
			kind := "gamepad"
			if device.Joy < 0 {
				kind = "keyboard"
			}
			setupName := ""
			if p := sys.cfg.ButtonSetup["buttonsetup_"+device.Setup]; p != nil {
				setupName = p.Name
			}
			p := InputParticipant{}
			if owner >= 0 {
				p = sys.inputs.Participants[owner]
			}
			out.Append(toLValue(l, map[string]interface{}{
				"id":          device.ID,
				"name":        device.Name,
				"kind":        kind,
				"joy":         device.Joy,
				"keyboard":    device.Keyboard,
				"setup":       device.Setup,
				"setupName":   setupName,
				"connected":   device.Connected,
				"participant": owner + 1,
				"side":        p.Side,
				"ready":       p.Ready,
				"order":       p.joined,
				"readyOrder":  p.confirmed,
				"primary":     owner < 0 || p.Device == device.ID,
				"available":   owner < 0 || sys.inputs.participantConnected(owner),
				"conflict":    sys.keyboardConflict(device.ID),
				"preferredSide": int(sys.cfg.preferredSide(device)),
				"rumble":      sys.cfg.rumbleEnabled(device),
				"hasRumble":   device.Joy >= 0 && device.Connected && input.HasRumble(device.Joy),
				"raw":         device.Raw,
			}))
		}
		l.Push(out)
		return 1
	})
	luaRegister(l, "inputGetGlyphDevice", func(l *lua.LState) int {
		id, side := 0, TS_None
		if device := sys.glyphDevice(0); device != nil {
			id = device.ID
			if owner := sys.inputs.owner(id); owner >= 0 {
				side = sys.inputs.Participants[owner].Side
			}
		}
		if nc := sys.inputConnection(); nc != nil {
			side = TeamSide(nc.locIn%2 + 1)
		}
		l.Push(lua.LNumber(id))
		l.Push(lua.LNumber(side))
		return 2
	})
	luaRegister(l, "inputGetGlyphPack", func(l *lua.LState) int {
		id := 0
		if !nilArg(l, 1) {
			id = int(numArg(l, 1))
		}
		l.Push(lua.LString(sys.hintGlyphPack(sys.glyphDevice(id))))
		return 1
	})
	luaRegister(l, "inputGetGlyphPacks", func(l *lua.LState) int {
		out := l.NewTable()
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			l.Push(out)
			return 1
		}
		chosen := sys.cfg.controllerGlyphs(device)
		add := func(id, name string, automatic bool) {
			out.Append(toLValue(l, map[string]interface{}{
				"id":        id,
				"name":      name,
				"selected":  id == chosen,
				"automatic": automatic,
			}))
		}
		add("", "", true)
		for _, id := range sys.motif.glyphPacks(glyphDeviceType(device)) {
			add(id, sys.motif.ControllerGlyphs.Controller[id].Label, false)
		}
		l.Push(out)
		return 1
	})
	luaRegister(l, "inputGetMapping", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			return 0
		}
		l.Push(mappingTable(l, sys.inputCfg.mapping(device)))
		return 1
	})
	luaRegister(l, "inputGetMappingDefaults", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			return 0
		}
		m := device.defaultMapping()
		if device.Joy < 0 {
			m = ControllerMapping{}
			var p ControllerMappingProperties
			if sys.cfg.shippedSection("controllermapping_"+device.Keyboard, &p) {
				m = p.mapping()
			}
		}
		l.Push(mappingTable(l, m))
		return 1
	})
	luaRegister(l, "inputGetMenuDevice", func(l *lua.LState) int {
		id := sys.inputs.MenuDevice
		if sys.netplay() && len(sys.inputs.Participants) > 0 {
			id = sys.inputs.Participants[0].Device
		} else if p := sys.menuPlayer - 1; p >= 0 && p < len(sys.inputRemap) {
			// The pause menu belongs to the player who opened it.
			if active := sys.inputs.activeDevice(sys.inputRemap[p]); active != 0 {
				id = active
			}
		}
		l.Push(lua.LNumber(id))
		return 1
	})
	luaRegister(l, "inputGetPhysicalHeld", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil || !device.Connected || !input.IsJoystickPresent(device.Joy) {
			l.Push(lua.LString(""))
			return 1
		}
		if device.Raw {
			l.Push(lua.LString(rawHeld(device.Joy)))
			return 1
		}
		state := input.controllerstate[device.Joy]
		// Capture directions and triggers before buttons.
		for _, analog := range []bool{true, false} {
			for i, name := range virtualControlNames {
				vc := VirtualControl(i)
				if vc.analog() != analog {
					continue
				}
				if _, held := state.controlLevel(vc); held {
					l.Push(lua.LString(name))
					return 1
				}
			}
		}
		l.Push(lua.LString(""))
		return 1
	})
	luaRegister(l, "inputGetPlayerDevice", func(l *lua.LState) int {
		l.Push(lua.LNumber(sys.playerGlyphDevice(int(numArg(l, 1)) - 1)))
		return 1
	})
	luaRegister(l, "inputGetPlayerKind", func(l *lua.LState) int {
		l.Push(lua.LString(sys.playerKind(int(numArg(l, 1)) - 1)))
		return 1
	})
	luaRegister(l, "inputGetSessionSetup", func(l *lua.LState) int {
		player := int(numArg(l, 1)) - 1
		if player < 0 || player >= len(sys.inputRemap) {
			return 0
		}
		setup, ok := sys.sessionSetups[sys.inputRemap[player]]
		if !ok {
			return 0
		}
		definition := setup.definition
		if !nilArg(l, 2) && boolArg(l, 2) {
			definition = setup.initial
		}
		l.Push(setupTable(l, "session", definition))
		return 1
	})
	luaRegister(l, "inputGetSetup", func(l *lua.LState) int {
		id := strArg(l, 1)
		p := sys.cfg.ButtonSetup["buttonsetup_"+id]
		if p == nil {
			return 0
		}
		l.Push(setupTable(l, id, p))
		return 1
	})
	luaRegister(l, "inputGetSetupDefaults", func(l *lua.LState) int {
		id := strArg(l, 1)
		current := sys.cfg.ButtonSetup["buttonsetup_"+id]
		if current == nil {
			return 0
		}
		var p ButtonSetupProperties
		if !sys.cfg.shippedSection("buttonsetup_"+id, &p) {
			for _, sec := range sys.cfg.DefaultOnlyIni.Sections() {
				if strings.HasPrefix(strings.ToLower(sec.Name()), "buttonsetup_") && sys.cfg.shippedSection(iniSectionID(sec), &p) &&
					p.keyboard() == current.keyboard() {
					break
				}
				p = ButtonSetupProperties{Type: current.Type}
			}
		}
		p.Name = current.Name
		l.Push(setupTable(l, id, &p))
		return 1
	})
	luaRegister(l, "inputGetSetupState", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		var frame InputFrame
		setup := &ButtonSetup{}
		var localDraft bool
		if !nilArg(l, 3) {
			player := int(numArg(l, 3)) - 1
			if player >= 0 && player < len(sys.commandLists) {
				if cl := sys.commandLists[player]; cl != nil && cl.Buffer != nil {
					frame = cl.Buffer.frame
					channel := sys.uiControllerKey(player)
					setup = sys.channelSetup(channel)
					if device != nil && device.Joy < 0 && !nilArg(l, 2) {
						localDraft = device.ID == sys.inputs.activeDevice(sys.localInputParticipant(channel))
					}
				}
			}
		} else {
			setup = sys.deviceSetup(device)
		}
		if !nilArg(l, 2) {
			setup = setupFromTable(tableArg(l, 2)).setup()
		}
		// Online, the keyboard's owner tests unsaved keys on the keyboard itself.
		if nilArg(l, 3) || localDraft && setup.keyboard {
			frame = sys.sampleDevice(device, setup)
		}
		buttons, axes := frame.battle(setup)
		held, analog := l.NewTable(), l.NewTable()
		for i, name := range engineButtonNames {
			held.RawSetString(name, lua.LBool(buttons[i]))
		}
		for i, name := range virtualControlNames {
			if vc := VirtualControl(i); vc.analog() {
				a := virtualControlAxis[vc]
				analog.RawSetString(name, lua.LBool(axes[a[0]]*float32(a[1])*127 > virtualThreshold(vc)))
			}
		}
		l.Push(held)
		l.Push(analog)
		return 2
	})
	luaRegister(l, "inputGetVirtualPressed", func(l *lua.LState) int {
		token := ""
		if !nilArg(l, 2) {
			player := int(numArg(l, 2)) - 1
			if player >= 0 && player < len(sys.commandLists) {
				if cl := sys.commandLists[player]; cl != nil && cl.Buffer != nil {
					for i, held := range cl.Buffer.vb {
						if held == 1 {
							token = virtualControlNames[i]
							break
						}
					}
				}
			}
		} else {
			sys.pollDevices()
			id := int(numArg(l, 1))
			for _, device := range sys.inputs.Devices {
				if (id == 0 || device.ID == id) && device.Connected && token == "" {
					for i, pressed := range device.pressed {
						if pressed {
							token = virtualControlNames[i]
							break
						}
					}
				}
			}
		}
		l.Push(lua.LString(token))
		return 1
	})
	luaRegister(l, "inputGetVirtualState", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		var f VirtualFrame
		if device != nil && device.Connected {
			m := sys.inputCfg.mapping(device)
			if !nilArg(l, 2) {
				m = mappingFromTable(tableArg(l, 2), device)
			}
			f = device.sample(&m)
		} else if !nilArg(l, 3) {
			slot := int(numArg(l, 3)) - 1
			if slot >= 0 && slot < len(sys.commandLists) {
				if cl := sys.commandLists[slot]; cl != nil && cl.Buffer != nil {
					f = cl.Buffer.frame.menu()
				}
			}
		}
		held, level := l.NewTable(), l.NewTable()
		for i, name := range virtualControlNames {
			held.RawSetString(name, lua.LBool(f.held(VirtualControl(i))))
			level.RawSetString(name, lua.LNumber(f.level(VirtualControl(i))))
		}
		l.Push(held)
		l.Push(level)
		return 2
	})
	luaRegister(l, "inputIsLocal", func(l *lua.LState) int {
		l.Push(lua.LBool(!sys.netplay()))
		return 1
	})
	luaRegister(l, "inputIsSetupButton", func(l *lua.LState) int {
		l.Push(lua.LBool(setupButtonMask(strArg(l, 1)) != 0))
		return 1
	})
	luaRegister(l, "inputKeepSide", func(l *lua.LState) int {
		side := TeamSide(numArg(l, 1))
		for i, p := range sys.inputs.Participants {
			if p.Side != side {
				delete(sys.inputs.sharedDevices, i)
				sys.inputs.Participants[i] = InputParticipant{}
			}
		}
		return 0
	})
	luaRegister(l, "inputNewSetup", func(l *lua.LState) int {
		p := setupFromTable(tableArg(l, 1))
		if p.Name == "" {
			l.Push(lua.LString(""))
			return 1
		}
		id, err := sys.cfg.addButtonSetup(p, strArg(l, 2))
		if err != nil {
			l.RaiseError("%v", err)
		}
		sys.loadInputConfig(&sys.cfg)
		if !nilArg(l, 3) {
			sys.setDeviceSetup(int(numArg(l, 3)), id)
		}
		l.Push(lua.LString(id))
		return 1
	})
	luaRegister(l, "inputPlayerDisconnected", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.hintPlayerDisconnected(int(numArg(l, 1)) - 1)))
		return 1
	})
	luaRegister(l, "inputRenameDevice", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		name := strings.TrimSpace(strArg(l, 2))
		if device == nil || name == "" {
			l.Push(lua.LBool(false))
			return 1
		}
		device.Name = name
		sys.saveDeviceMapping(device, sys.inputCfg.mapping(device))
		l.Push(lua.LBool(true))
		return 1
	})
	luaRegister(l, "inputResetForMenus", func(l *lua.LState) int {
		if !sys.netplay() {
			sys.resetInputForMenus()
		}
		return 0
	})
	luaRegister(l, "inputRestoreDefaults", func(l *lua.LState) int {
		for key := range sys.cfg.ButtonSetup {
			sys.cfg.removeButtonSetup(strings.TrimPrefix(key, "buttonsetup_"))
		}
		for key := range sys.cfg.ControllerMapping {
			if strings.HasPrefix(key, "controllermapping_controller_") {
				sys.cfg.removeControllerMapping(strings.TrimPrefix(key, "controllermapping_"))
			}
		}
		for _, sec := range sys.cfg.DefaultOnlyIni.Sections() {
			key := iniSectionID(sec)
			if strings.HasPrefix(key, "buttonsetup_") {
				var p ButtonSetupProperties
				if sys.cfg.shippedSection(key, &p) {
					_ = sys.cfg.saveButtonSetup(strings.TrimPrefix(key, "buttonsetup_"), &p)
				}
			} else if strings.HasPrefix(key, "controllermapping_") {
				var p ControllerMappingProperties
				if sec.MapTo(&p) == nil {
					_ = sys.cfg.saveControllerMapping(strings.TrimPrefix(key, "controllermapping_"), p.Name, p.mapping(), false)
				}
			}
		}
		// Removing setups cleared the device choices, so [Input] goes back last.
		sys.cfg.restoreInputDefaults()
		sys.loadInputConfig(&sys.cfg)
		sys.clearCommandBuffers()
		return 0
	})
	luaRegister(l, "inputSaveMapping", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			l.Push(lua.LBool(false))
			return 1
		}
		sys.saveDeviceMapping(device, mappingFromTable(tableArg(l, 2), device))
		// Synchronized buffers are match state, and only this peer saves its mapping.
		if !sys.synchronizedInput() {
			sys.clearCommandBuffers()
		}
		l.Push(lua.LBool(true))
		return 1
	})
	luaRegister(l, "inputSaveSessionSetup", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.saveSessionSetup(int(numArg(l, 1)), setupFromTable(tableArg(l, 2)))))
		return 1
	})
	luaRegister(l, "inputSaveSetup", func(l *lua.LState) int {
		id := strArg(l, 1)
		p := setupFromTable(tableArg(l, 2))
		if sys.cfg.ButtonSetup["buttonsetup_"+id] == nil || p.Name == "" {
			l.Push(lua.LBool(false))
			return 1
		}
		if err := sys.cfg.saveButtonSetup(id, p); err != nil {
			l.RaiseError("%v", err)
		}
		sys.loadInputConfig(&sys.cfg)
		sys.clearCommandBuffers()
		l.Push(lua.LBool(true))
		return 1
	})
	luaRegister(l, "inputSessionCapture", func(l *lua.LState) int {
		channel := sys.uiControllerKey(int(numArg(l, 1)) - 1)
		if channel < 0 || channel >= len(sys.menuChannels) {
			l.Push(lua.LFalse)
			return 1
		}
		menu := &sys.menuChannels[channel]
		local := sys.localInputParticipant(channel) >= 0 && sys.inputConnection() != nil
		if !nilArg(l, 3) && boolArg(l, 3) {
			menu.captureGeneration++
			if menu.captureGeneration == 0 {
				menu.captureGeneration = 1
			}
			if local {
				sys.netMenuCapture = false
			}
		}
		if local && !nilArg(l, 2) && boolArg(l, 2) {
			sys.netMenuCapture = true
		}
		l.Push(lua.LBool(menu.capture && menu.captureReceived == menu.captureGeneration))
		return 1
	})
	luaRegister(l, "inputSetDeviceSetup", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.setDeviceSetup(int(numArg(l, 1)), strArg(l, 2))))
		return 1
	})
	luaRegister(l, "inputSetGlyphDevice", func(l *lua.LState) int {
		sys.noteGlyphInput(int(numArg(l, 1)))
		return 0
	})
	luaRegister(l, "inputSetGlyphPack", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			l.Push(lua.LFalse)
			return 1
		}
		err := sys.cfg.rememberControllerGlyphs(device, strings.ToLower(strArg(l, 2)))
		if err != nil {
			LogMessage("Unable to remember controller glyphs: %v", err)
		}
		l.Push(lua.LBool(err == nil))
		return 1
	})
	luaRegister(l, "inputSetMenuFocus", func(l *lua.LState) int {
		previous := sys.menuFocus
		sys.menuFocus = int(numArg(l, 1))
		if device := sys.inputs.device(sys.menuFocus); device != nil && !sys.netplay() {
			sys.inputs.MenuDevice = device.ID
		}
		l.Push(lua.LNumber(previous))
		return 1
	})
	luaRegister(l, "inputSetPreferredSide", func(l *lua.LState) int {
		device, side := sys.inputs.device(int(numArg(l, 1))), TeamSide(numArg(l, 2))
		if device == nil || side < TS_None || side > TS_Right {
			l.Push(lua.LFalse)
			return 1
		}
		err := sys.cfg.rememberPreferredSide(device, side)
		if err != nil {
			LogMessage("Unable to remember preferred side: %v", err)
		}
		l.Push(lua.LBool(err == nil))
		return 1
	})
	luaRegister(l, "inputSetReady", func(l *lua.LState) int {
		sys.inputs.setReady(int(numArg(l, 1)), boolArg(l, 2))
		return 0
	})
	luaRegister(l, "inputSetRumble", func(l *lua.LState) int {
		device := sys.inputs.device(int(numArg(l, 1)))
		if device == nil {
			l.Push(lua.LFalse)
			return 1
		}
		err := sys.cfg.rememberRumble(device, boolArg(l, 2))
		if err != nil {
			LogMessage("Unable to remember rumble: %v", err)
		}
		l.Push(lua.LBool(err == nil))
		return 1
	})
	luaRegister(l, "inputSetupEditable", func(l *lua.LState) int {
		id := strArg(l, 1)
		device := sys.inputs.device(int(numArg(l, 2)))
		owned := device != nil && sys.cfg.ButtonSetup["buttonsetup_"+id] != nil &&
			!sys.cfg.shippedSection("buttonsetup_"+id, &ButtonSetupProperties{})
		for key, setup := range sys.cfg.Input.ButtonSetup {
			if setup == id && key != device.preferenceKey() {
				owned = false
			}
		}
		for _, other := range sys.inputs.Devices {
			if other.Setup == id && device != nil && other.ID != device.ID && other.preferenceKey() != device.preferenceKey() {
				owned = false
			}
		}
		l.Push(lua.LBool(owned))
		return 1
	})
	luaRegister(l, "jsonDecode", func(*lua.LState) int {
		path := strArg(l, 1)

		f, err := os.Open(path)
		if err != nil {
			l.RaiseError("jsonDecode: open %s: %v", path, err)
			return 0
		}
		defer f.Close()

		lv, err := jsonToLuaValue(l, f) // uses json.Decoder with UseNumber() inside
		if err != nil {
			l.RaiseError("jsonDecode: parse %s: %v", path, err)
			return 0
		}

		l.Push(lv)
		return 1
	})
	luaRegister(l, "jsonEncode", func(*lua.LState) int {
		lv := l.Get(1)
		path := strArg(l, 2)
		goVal, err := luaToJsonValue(lv, nil)
		if err != nil {
			l.RaiseError("%v", err)
			return 0
		}

		// Stable key order: encoding/json sorts map keys deterministically.
		// Use pretty output; switch to json.Marshal for compact if preferred.
		data, err := json.MarshalIndent(goVal, "", "  ")
		if err != nil {
			l.RaiseError("jsonEncode: %v", err)
			return 0
		}

		// Ensure parent directory exists (if any)
		dir := filepath.Dir(path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				l.RaiseError("jsonEncode: mkdir %s: %v", dir, err)
				return 0
			}
		}

		if err := os.WriteFile(path, data, 0o644); err != nil {
			l.RaiseError("jsonEncode: write %s: %v", path, err)
			return 0
		}
		return 0
	})
	luaRegister(l, "loadAnimTable", func(l *lua.LState) int {
		def := ""
		if !nilArg(l, 1) {
			def = strArg(l, 1)
		}
		if def == "" {
			l.RaiseError("loadAnimTable: expected animation file path")
		}
		// Arg2: SFF userdata (optional). If omitted/nil, we create an empty SFF.
		var sff *Sff
		if !nilArg(l, 2) {
			if v, ok := toUserData(l, 2).(*Sff); ok && v != nil {
				sff = v
			} else {
				// Be strict if provided but wrong type.
				userDataError(l, 2, sff)
				return 0
			}
		}
		if sff == nil {
			sff = newSff(SffTypeOther)
		}
		raw, err := LoadText(def)
		if err != nil {
			l.RaiseError("\nCan't load anim table %v: %v\n", def, err.Error())
			return 0
		}
		at := ReadAnimationTable(def, sff, &sff.palList, NormalizeNewlines(raw), true)
		// Build Lua table with NUMERIC keys (so it prints like [110] => userdata ...)
		tbl := l.NewTable()
		// Deterministic iteration order
		keys := make([]int, 0, len(at.anims))
		for k := range at.anims {
			keys = append(keys, int(k))
		}
		sort.Ints(keys)
		for _, ki := range keys {
			anim := at.anims[int32(ki)]
			if anim == nil {
				continue
			}
			// toLValue will wrap *Animation into userdata
			tbl.RawSetInt(ki, toLValue(l, anim))
		}
		l.Push(tbl)
		return 1
	})
	luaRegister(l, "loadCancel", func(*lua.LState) int {
		sys.loadCancel()
		return 0
	})
	luaRegister(l, "loadDebugFont", func(l *lua.LState) int {
		ts := NewTextSprite()
		ts.palfx.ignoreAllPalFX = true
		f, err := loadFnt(strArg(l, 1), -1)
		if err != nil {
			l.RaiseError("\nCan't load %v: %v\n", strArg(l, 1), err.Error())
		}
		ts.fnt = f
		if !nilArg(l, 2) {
			ts.xscl, ts.yscl = float32(numArg(l, 2)), float32(numArg(l, 2))
		}
		sys.debugFont = ts
		return 0
	})
	luaRegister(l, "loadDebugInfo", func(l *lua.LState) int {
		tableArg(l, 1).ForEach(func(_, value lua.LValue) {
			sys.listLFunc = append(sys.listLFunc, sys.luaLState.GetGlobal(lua.LVAsString(value)).(*lua.LFunction))
		})
		return 0
	})
	luaRegister(l, "loadDebugStatus", func(l *lua.LState) int {
		sys.statusLFunc, _ = sys.luaLState.GetGlobal(strArg(l, 1)).(*lua.LFunction)
		return 0
	})
	luaRegister(l, "loadFightScreen", func(l *lua.LState) int {
		def := ""
		if !nilArg(l, 1) {
			def = strArg(l, 1)
		}
		fs, err := loadFightScreen(def)
		if err != nil {
			l.RaiseError("\nCan't load fight screen %v: %v\n", def, err.Error())
		}
		sys.fightScreen = *fs
		return 0
	})
	luaRegister(l, "loadFile", func(l *lua.LState) int {
		filename := strArg(l, 1)
		text, err := LoadText(filename)
		if err != nil {
			l.Push(lua.LNil)
			l.Push(lua.LString(err.Error()))
			return 2
		}
		chunkName := strings.ReplaceAll(filename, "\\", "/")
		if !strings.HasPrefix(chunkName, "@") {
			chunkName = "@" + chunkName
		}
		fn, err := l.Load(strings.NewReader(text), chunkName)
		if err != nil {
			l.Push(lua.LNil)
			l.Push(lua.LString(err.Error()))
			return 2
		}
		l.Push(fn)
		return 1
	})
	luaRegister(l, "loadGameOption", func(l *lua.LState) int {
		if !nilArg(l, 1) {
			cfg, err := loadConfig(strArg(l, 1))
			if err != nil {
				l.RaiseError("\nCan't load %v: %v\n", strArg(l, 1), err.Error())
			}
			sys.cfg = *cfg
		}
		lv := toLValue(l, sys.cfg)
		l.Push(lv)
		return 1
	})
	luaRegister(l, "loading", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.loader.busy()))
		return 1
	})
	luaRegister(l, "loadIni", func(l *lua.LState) int {
		def := ""
		if !nilArg(l, 1) {
			def = strArg(l, 1)
		}
		if def == "" {
			l.RaiseError("loadIniTable: expected ini filename")
		}
		normalizeSections := true
		if !nilArg(l, 2) {
			normalizeSections = boolArg(l, 2)
		}
		keepMeta := false
		if !nilArg(l, 3) {
			keepMeta = boolArg(l, 3)
		}
		raw, err := LoadText(def)
		if err != nil {
			l.RaiseError("\nCan't load ini %v: %v\n", def, err.Error())
		}
		opts := ini.LoadOptions{
			SkipUnrecognizableLines:   true,
			PreserveSurroundedQuote:   true,
			UnescapeValueDoubleQuotes: false,
		}
		iniFile, err := LoadINIText(raw, opts)
		if err != nil {
			l.RaiseError("\nCan't parse ini %v: %v\n", def, err.Error())
		}
		l.Push(iniToLuaTable(l, iniFile, normalizeSections, keepMeta))
		return 1
	})
	luaRegister(l, "loadMotif", func(l *lua.LState) int {
		def := ""
		if !nilArg(l, 1) {
			def = strArg(l, 1)
		}
		m, err := loadMotif(def)
		if err != nil {
			l.RaiseError("\nCan't load motif %v: %v\n", def, err.Error())
		}
		sys.motif = *m

		// defaults-only INI (for values baseline)
		defIni := sys.motif.DefaultOnlyIni
		if defIni == nil {
			defIni, _ = ini.Load([]byte(preprocessINIContent(NormalizeNewlines(string(defaultMotif)))))
		}

		getTbl := func(t *lua.LTable, path []string) *lua.LTable {
			cur := t
			for _, k := range path {
				n, _ := cur.RawGetString(k).(*lua.LTable)
				if n == nil {
					return nil
				}
				cur = n
			}
			return cur
		}
		ensureTbl := func(p *lua.LTable, key string) *lua.LTable {
			if t, ok := p.RawGetString(key).(*lua.LTable); ok && t != nil {
				return t
			}
			t := l.NewTable()
			p.RawSetString(key, t)
			return t
		}
		// Requires PreserveSurroundedQuote=true when loading INI files.
		normalizeMenuValue := func(v string) (string, bool) {
			raw := v
			if len(raw) >= 2 {
				if (raw[0] == '"' && raw[len(raw)-1] == '"') ||
					(raw[0] == '\'' && raw[len(raw)-1] == '\'') {
					inner := raw[1 : len(raw)-1]
					return inner, inner == ""
				}
			}
			trimmed := strings.TrimSpace(raw)
			return trimmed, trimmed == ""
		}

		isEmpty := func(v string) bool {
			_, empty := normalizeMenuValue(v)
			return empty
		}
		isSpacerKey := func(name string) bool {
			n := strings.ToLower(name)
			if !strings.HasPrefix(n, "spacer") {
				return false
			}
			if len(n) == len("spacer") {
				return true
			}
			for _, r := range n[len("spacer"):] {
				if r < '0' || r > '9' {
					return false
				}
			}
			return true
		}
		eachIniKeys := func(file *ini.File, sec, pref string, fn func(rest, val string)) {
			if file == nil || sec == "" {
				return
			}
			// Choose the language-appropriate section name transparently.
			lp := strings.ToLower(pref)
			// Overlay semantics: [Section] then [<lang>.Section]
			for _, secName := range ResolveLangSectionNames(file, sec, SelectedLanguage()) {
				s, err := file.GetSection(secName)
				if err != nil || s == nil {
					continue
				}
				for _, k := range s.Keys() {
					n := k.Name()
					if strings.HasPrefix(strings.ToLower(n), lp) {
						fn(n[len(pref):], k.Value())
					}
				}
			}
		}
		hasIniPrefix := func(file *ini.File, sec, pref string) bool {
			if file == nil || sec == "" {
				return false
			}
			lp := strings.ToLower(pref)
			for _, secName := range ResolveLangSectionNames(file, sec, SelectedLanguage()) {
				s, err := file.GetSection(secName)
				if err != nil || s == nil {
					continue
				}
				for _, k := range s.Keys() {
					if strings.HasPrefix(strings.ToLower(k.Name()), lp) {
						return true
					}
				}
			}
			return false
		}
		customPauseMenuSections := func(file *ini.File) []string {
			if file == nil {
				return nil
			}
			seen := map[string]bool{}
			var out []string
			for _, s := range file.Sections() {
				raw := s.Name()
				if raw == ini.DEFAULT_SECTION {
					continue
				}
				_, base, _ := splitLangPrefix(raw)
				base = strings.TrimSpace(base)
				if base == "" {
					continue
				}
				lower := strings.ToLower(base)
				if !strings.HasSuffix(lower, " pause menu") {
					continue
				}
				// root; all other [* Pause Menu] are derived
				if lower == "pause menu" || seen[lower] {
					continue
				}
				seen[lower] = true
				out = append(out, base)
			}
			return out
		}

		// values: defaults baseline + non-empty user overlays
		populateItemName := func(sec string, path []string, pref, mode string, root *lua.LTable) {
			dst := getTbl(root, path)
			if dst == nil {
				return
			}
			items, _ := dst.RawGetString("itemname").(*lua.LTable)
			if items == nil {
				return
			}

			apply := func(rest, v string, onlyIfMissing bool) {
				val, empty := normalizeMenuValue(v)
				if mode == "flat" {
					k := strings.ReplaceAll(rest, ".", "_")
					// Empty-valued keys disable/remove the entry (override defaults).
					if empty {
						items.RawSetString(k, lua.LNil)
						return
					}
					if onlyIfMissing && items.RawGetString(k) != lua.LNil {
						return
					}
					items.RawSetString(k, lua.LString(val))
					return
				}
				parts := strings.Split(rest, ".")
				elem, field := "default", parts[0]
				if len(parts) >= 2 {
					elem, field = parts[0], parts[1]
				}
				// Empty disables/removes the field from the existing elem table (override defaults).
				if empty {
					if t, ok := items.RawGetString(elem).(*lua.LTable); ok && t != nil {
						t.RawSetString(field, lua.LNil)
					}
					return
				}
				t := ensureTbl(items, elem)
				if onlyIfMissing && t.RawGetString(field) != lua.LNil {
					return
				}
				t.RawSetString(field, lua.LString(val))
			}

			// baseline from defaults
			eachIniKeys(defIni, sec, pref, func(r, v string) { apply(r, v, false) })
			// user overlays (empty disables/removes)
			eachIniKeys(sys.motif.UserIniFile, sec, pref, func(r, v string) { apply(r, v, false) })
		}

		// Flatten menu.hint.text.<path> keys (dots -> underscores) into the
		// menu.hint.text subtable, so lookups match an item's paramname.
		populateHint := func(sec string, path []string, root *lua.LTable) {
			dst := getTbl(root, append(append([]string{}, path...), "hint"))
			if dst == nil {
				return
			}
			// Replace any generically parsed text table (which keys by last part
			// only) with one keyed by the full flattened path.
			text := l.NewTable()
			dst.RawSetString("text", text)
			apply := func(rest, v string) {
				val, empty := normalizeMenuValue(v)
				k := strings.ReplaceAll(rest, ".", "_")
				if empty {
					text.RawSetString(k, lua.LNil)
					return
				}
				text.RawSetString(k, lua.LString(val))
			}
			eachIniKeys(defIni, sec, "menu.hint.text.", func(r, v string) { apply(r, v) })
			eachIniKeys(sys.motif.UserIniFile, sec, "menu.hint.text.", func(r, v string) { apply(r, v) })
		}

		// order for flat itemname.*
		buildFlatOrder := func(sec string, path []string, pref string, root *lua.LTable) {
			dst := getTbl(root, path)
			if dst == nil {
				return
			}
			type entry struct {
				flat, base, parent string
				disabled   bool
			}
			collect := func(file *ini.File, sec string) (out []entry) {
				if file == nil || sec == "" {
					return
				}
				lp := strings.ToLower(pref)
				// Build effective entries per overlay semantics:
				// [Section] then [<lang>.Section] overwriting values/disabled flags.
				byFlat := map[string]entry{}
				var order []string

				addFrom := func(s *ini.Section) {
					if s == nil {
						return
					}
					for _, k := range s.Keys() {
						n := k.Name()
						if !strings.HasPrefix(strings.ToLower(n), lp) {
							continue
						}
						p := n[len(pref):]
						base, parent := p, ""
						if i := strings.LastIndex(base, "."); i >= 0 {
							base, parent = base[i+1:], strings.ReplaceAll(p[:i], ".", "_")
						}
						e := entry{
							flat:     strings.ReplaceAll(p, ".", "_"),
							base:     strings.ToLower(base),
							parent:   parent,
							disabled: isEmpty(k.Value()),
						}
						if _, ok := byFlat[e.flat]; !ok {
							order = append(order, e.flat)
						}
						byFlat[e.flat] = e
					}
				}

				for _, secName := range ResolveLangSectionNames(file, sec, SelectedLanguage()) {
					s, err := file.GetSection(secName)
					if err != nil || s == nil {
						continue
					}
					addFrom(s)
				}

				for _, flat := range order {
					out = append(out, byFlat[flat])
				}
				return
			}

			user := collect(sys.motif.UserIniFile, sec)
			defs := collect(sys.motif.IniFile, sec)

			seenFlat := map[string]bool{}     // exact items we've added (e.g. "menuversus_back")
			seenBase := map[string]bool{}     // leafs the user motif placed (e.g. "arcade", "survival")
			disabledFlat := map[string]bool{} // exact items disabled
			disabledBase := map[string]bool{} // leaf/suffix disabled via any user empty assignment

			// Pre-seed disabledFlat with user-disabled keys so descendant suppression works
			// even if children appear before the disabled parent key in INI ordering.
			enabledBase := map[string]bool{}
			userDisabledBase := map[string]bool{}
			for _, e := range user {
				if e.disabled {
					disabledFlat[e.flat] = true
					userDisabledBase[e.base] = true
				} else {
					enabledBase[e.base] = true
				}
			}
			for b := range userDisabledBase {
				// Only treat the leaf as globally disabled if the non-empty value for the same leaf is not defined somewhere else.
				if !enabledBase[b] {
					disabledBase[b] = true
				}
			}

			// If a parent/submenu key is disabled, its descendants must be suppressed too.
			isUnderDisabled := func(flat string) bool {
				for p := range disabledFlat {
					if strings.HasPrefix(flat, p+"_") {
						return true
					}
				}
				return false
			}

			var final []string
			indexOf := func(flat string) int {
				for i, f := range final {
					if f == flat {
						return i
					}
				}
				return -1
			}
			// Default items the user motif skips stay next to their default neighbours,
			// instead of moving to the end of the menu.
			insertDefault := func(arr []entry, k int) {
				e := arr[k]
				at := -1
				for i := k - 1; i >= 0 && at < 0; i-- {
					if arr[i].parent == e.parent && seenFlat[arr[i].flat] {
						if idx := indexOf(arr[i].flat); idx >= 0 {
							at = idx + 1
						}
					}
				}
				for i := k + 1; i < len(arr) && at < 0; i++ {
					if arr[i].parent == e.parent && seenFlat[arr[i].flat] {
						at = indexOf(arr[i].flat)
					}
				}
				if at < 0 {
					final = append(final, e.flat)
					return
				}
				final = append(final, "")
				copy(final[at+1:], final[at:])
				final[at] = e.flat
			}
			process := func(arr []entry, isDefault bool) {
				for k, e := range arr {
					if e.disabled {
						disabledFlat[e.flat] = true
						continue
					}
					// If the user disabled this leaf via any suffix match, suppress default entries for it.
					if isDefault && disabledBase[e.base] {
						continue
					}
					// If this key is disabled (directly) or is a descendant of a disabled submenu, skip it.
					if disabledFlat[e.flat] || isUnderDisabled(e.flat) {
						continue
					}
					// Never include the same *exact* key twice (including spacers).
					if seenFlat[e.flat] {
						continue
					}
					// A user entry moves the item, so drop its default position. Only user entries do this:
					// defaults may reuse a name across submenus, and back/spacer* repeat by design.
					if isDefault && e.base != "back" && !isSpacerKey(e.base) && seenBase[e.base] {
						continue
					}
					seenFlat[e.flat] = true
					if isDefault {
						insertDefault(arr, k)
					} else {
						seenBase[e.base] = true
						final = append(final, e.flat)
					}
				}
			}

			process(user, false)
			process(defs, true)

			sort.SliceStable(final, func(i, j int) bool {
				return strings.Count(final[i], "_") < strings.Count(final[j], "_")
			})

			t := l.NewTable()
			for _, v := range final {
				t.Append(lua.LString(v))
			}
			dst.RawSetString("itemname_order", t)
		}

		// order for teammenu.itemname.*
		buildTeamOrder := func(primary string, path []string, root *lua.LTable) {
			dst := getTbl(root, path)
			if dst == nil {
				return
			}
			// We will build a map: element ("default", "teamarcade", etc.) -> ordered list of fields.
			items, _ := dst.RawGetString("itemname").(*lua.LTable)
			if items == nil {
				return
			}

			type entry struct {
				elem     string // "default" or gamemode (e.g. "teamarcade")
				field    string // single/simul/turns/tag
				disabled bool
			}
			collect := func(file *ini.File, sec string) (out []entry) {
				if file == nil || sec == "" {
					return
				}
				const pref = "teammenu.itemname."
				lp := strings.ToLower(pref)
				// Overlay semantics: [Section] then [<lang>.Section]
				byKey := map[string]entry{} // key = elem|field
				var order []string

				addFrom := func(s *ini.Section) {
					if s == nil {
						return
					}
					for _, k := range s.Keys() {
						n := k.Name()
						ln := strings.ToLower(n)
						if !strings.HasPrefix(ln, lp) {
							continue
						}
						rest := n[len(pref):]
						ps := strings.Split(rest, ".")
						elem := "default"
						field := ""
						if len(ps) == 1 {
							field = strings.ToLower(ps[0])
						} else {
							elem = strings.ToLower(ps[0])
							field = strings.ToLower(ps[len(ps)-1])
						}
						e := entry{elem: elem, field: field, disabled: isEmpty(k.Value())}
						key := elem + "|" + field
						if _, ok := byKey[key]; !ok {
							order = append(order, key)
						}
						byKey[key] = e
					}
				}

				for _, secName := range ResolveLangSectionNames(file, sec, SelectedLanguage()) {
					s, err := file.GetSection(secName)
					if err != nil || s == nil {
						continue
					}
					addFrom(s)
				}
				for _, k := range order {
					out = append(out, byKey[k])
				}
				return
			}

			user := collect(sys.motif.UserIniFile, primary)
			defs := collect(sys.motif.IniFile, primary)

			groupByElem := func(arr []entry) map[string][]entry {
				m := map[string][]entry{}
				for _, e := range arr {
					m[e.elem] = append(m[e.elem], e)
				}
				return m
			}
			uBy := groupByElem(user)
			dBy := groupByElem(defs)

			computeOrder := func(elem string) []string {
				seen := map[string]bool{}
				disabled := map[string]bool{}
				var final []string
				process := func(a []entry) {
					for _, e := range a {
						if e.disabled {
							disabled[e.field], seen[e.field] = true, true
							continue
						}
						if disabled[e.field] || seen[e.field] {
							continue
						}
						seen[e.field] = true
						final = append(final, e.field)
					}
				}
				process(uBy[strings.ToLower(elem)])
				process(dBy[strings.ToLower(elem)])
				return final
			}

			// Default order (used as fallback for elements without explicit order)
			defaultOrder := computeOrder("default")

			orders := l.NewTable()
			// Build an order table for every element present under itemname
			items.ForEach(func(k lua.LValue, _ lua.LValue) {
				elemName := k.String() // keep original key as-is
				elemKeyLower := strings.ToLower(elemName)
				order := computeOrder(elemKeyLower) // try specific gamemode
				if len(order) == 0 {
					order = defaultOrder // fallback to default order if none defined
				}
				list := l.NewTable()
				for _, f := range order {
					list.Append(lua.LString(f))
				}
				orders.RawSetString(elemName, list)
			})

			dst.RawSetString("itemname_order", orders)
		}

		lv := toLValue(l, sys.motif)
		lTable, ok := lv.(*lua.LTable)
		if !ok {
			l.RaiseError("Error: 'lv' is not a *lua.LTable")
			return 0
		}

		mi := []struct {
			sec  string
			path []string
		}{
			{"Title Info", []string{"title_info", "menu"}},
			{"Attract Mode", []string{"attract_mode", "menu"}},
			{"Option Info", []string{"option_info", "menu"}},
			{"Replay Info", []string{"replay_info", "menu"}},
			{"Pause Menu", []string{"pause_menu", "pause_menu", "menu"}},
			{"Rematch Info", []string{"rematch_info", "menu"}},
		}
		for _, s := range mi {
			populateItemName(s.sec, s.path, "menu.itemname.", "flat", lTable)
			buildFlatOrder(s.sec, s.path, "menu.itemname.", lTable)
			populateHint(s.sec, s.path, lTable)
		}
		// Handle every derived [* Pause Menu]
		for _, sec := range customPauseMenuSections(sys.motif.IniFile) {
			key := normalizeSectionName(sec)
			path := []string{"pause_menu", key, "menu"}
			// Normally defaults seeding ensures derived sections have a baseline.
			// Keep a conservative fallback to [Pause Menu] if itemname is truly absent.
			src := sec
			if !hasIniPrefix(defIni, sec, "menu.itemname.") && !hasIniPrefix(sys.motif.UserIniFile, sec, "menu.itemname.") {
				src = "Pause Menu"
			}
			populateItemName(src, path, "menu.itemname.", "flat", lTable)
			buildFlatOrder(src, path, "menu.itemname.", lTable)
			populateHint(src, path, lTable)
		}
		populateItemName("Select Info", []string{"select_info", "teammenu"}, "teammenu.itemname.", "team", lTable)
		buildTeamOrder("Select Info", []string{"select_info", "teammenu"}, lTable)

		l.Push(lTable)
		return 1
	})
	luaRegister(l, "loadStart", func(l *lua.LState) int {
		if !sys.cfg.Config.VsScreenLoading {
			sys.selMutex.RLock()
			for k, v := range sys.sel.selected {
				expected := int(sys.numSimul[k])
				if sys.tmode[k] == TM_Turns && sys.cfg.Config.TurnsLoading {
					expected = int(sys.numTurns[k])
				}
				if len(v) < expected {
					sys.selMutex.RUnlock()
					l.RaiseError("\nNot enough P%v side chars to load: expected %v, got %v\n", k+1, expected, len(v))
				}
			}
			sys.selMutex.RUnlock()
		}
		sys.selMutex.RLock()
		stageNo := sys.sel.selectedStageNo
		sys.selMutex.RUnlock()
		if stageNo == -1 {
			l.RaiseError("\nStage not selected for load\n")
		}
		// Always reset per-launch params; they must not leak across matches/modes.
		sys.selMutex.Lock()
		if sys.sel.gameParams == nil {
			sys.sel.gameParams = newGameParamsFromMotif(&sys.motif)
		}
		sys.sel.music = make(Music)
		sys.selMutex.Unlock()
		if !nilArg(l, 1) {
			entries := SplitAndTrim(StripComment(strArg(l, 1)), ",")
			sys.selMutex.Lock()
			sys.sel.gameParams.AppendParams(entries)
			sys.sel.music.AppendParams(sys.sel.gameParams.MusicEntries())
			sys.selMutex.Unlock()
		}
		sys.loadStart()
		// Reset the pre-match loading rendezvous each time we start a load.
		if sys.netConnection != nil {
			sys.netConnection.ResetLoadingPhase()
		}
		return 0
	})
	luaRegister(l, "loadState", func(*lua.LState) int {
		sys.loadStateFlag = true
		return 0
	})
	luaRegister(l, "loadStoryboard", func(l *lua.LState) int {
		if strArg(l, 1) == "" {
			return 0
		}
		s, err := loadStoryboard(strArg(l, 1))
		if err != nil {
			fmt.Printf("Warning: %v\n", err.Error())
			return 0
		}
		sys.storyboard = *s
		lv := toLValue(l, s)
		l.Push(lv)
		return 1
	})
	luaRegister(l, "loadText", func(l *lua.LState) int {
		path := strArg(l, 1)
		content, err := LoadText(path)
		if err != nil {
			l.Push(lua.LNil)
			return 1
		}
		l.Push(lua.LString(content))
		return 1
	})
	luaRegister(l, "localRandom", func(l *lua.LState) int {
		return luaRandom(l, func() int32 { return localRand.Int31n(IMax-1) + 1 })
	})
	luaRegister(l, "mapSet", func(*lua.LState) int {
		var scType int32
		if !nilArg(l, 3) && strArg(l, 3) == "add" {
			scType = 1
		}
		// Typed from the Lua value: numbers stay numeric, anything else is text
		var mv TypedValue
		if num, ok := l.Get(2).(lua.LNumber); ok {
			mv = TypedValue{Type: VT_Float, Num: float64(num)}
		} else {
			mv = TypedValue{Type: VT_String, Str: strArg(l, 2)}
		}
		sys.debugWC.mapSetValue(strArg(l, 1), mv, scType)
		return 0
	})
	luaRegister(l, "modelNew", func(l *lua.LState) int {
		if nilArg(l, 1) {
			l.Push(lua.LNil)
			return 1
		}
		mdl, err := loadglTFModel(strArg(l, 1))
		if err != nil {
			l.RaiseError("\nCan't load %v: %v\n", strArg(l, 1), err.Error())
		}
		sys.mainThreadTask <- func() {
			gfx.SetModelVertexData(1, mdl.vertexBuffer)
			gfx.SetModelIndexData(1, mdl.elementBuffer...)
		}
		sys.runMainThreadTask()
		l.Push(newUserData(l, mdl))
		return 1
	})
	luaRegister(l, "modifyGameOption", func(l *lua.LState) int {
		query := strArg(l, 1)
		// Handle the second argument which can be nil, string, or a table
		val := l.Get(2)
		var value interface{}
		if val.Type() == lua.LTBool {
			// Convert Lua bools to native Go bools
			value = lua.LVAsBool(val)
		} else if val == lua.LNil {
			// nil value means remove a map entry or clear an array depending on context
			value = nil
		} else if tbl, ok := val.(*lua.LTable); ok {
			// If a table is provided, treat it as an array of strings
			var arr []string
			tbl.ForEach(func(k, v lua.LValue) {
				arr = append(arr, v.String())
			})
			value = arr
		} else {
			// Otherwise, treat it as a string
			value = val.String()
		}

		// Pass interface{} value
		err := sys.cfg.SetValueUpdate(query, value)
		if err == nil {
			return 0
		}
		l.RaiseError("\nmodifyGameOption: %v\n", err.Error())
		return 0
	})
	luaRegister(l, "modifyMotif", func(l *lua.LState) int {
		query := strArg(l, 1)
		// Handle the second argument which can be nil, string, or a table
		val := l.Get(2)
		var value interface{}
		if val.Type() == lua.LTBool {
			// Convert Lua bools to native Go bools
			value = lua.LVAsBool(val)
		} else if val == lua.LNil {
			// nil value means remove a map entry or clear an array depending on context
			value = nil
		} else if tbl, ok := val.(*lua.LTable); ok {
			// If a table is provided, treat it as an array of strings
			var arr []string
			tbl.ForEach(func(k, v lua.LValue) {
				arr = append(arr, v.String())
			})
			value = arr
		} else {
			// Otherwise, treat it as a string
			value = val.String()
		}

		// Pass interface{} value
		err := sys.motif.SetValueUpdate(query, value)
		if err == nil {
			return 0
		}
		l.RaiseError("\nmodifyMotif: %v\n", err.Error())
		return 0
	})
	luaRegister(l, "modifyStoryboard", func(l *lua.LState) int {
		query := strArg(l, 1)
		// Handle the second argument which can be nil, string, or a table
		val := l.Get(2)
		var value interface{}
		if val.Type() == lua.LTBool {
			// Convert Lua bools to native Go bools
			value = lua.LVAsBool(val)
		} else if val == lua.LNil {
			// nil value means remove a map entry or clear an array depending on context
			value = nil
		} else if tbl, ok := val.(*lua.LTable); ok {
			// If a table is provided, treat it as an array of strings
			var arr []string
			tbl.ForEach(func(k, v lua.LValue) {
				arr = append(arr, v.String())
			})
			value = arr
		} else {
			// Otherwise, treat it as a string
			value = val.String()
		}

		// Pass interface{} value
		err := sys.storyboard.SetValueUpdate(query, value)
		if err == nil {
			return 0
		}
		l.RaiseError("\nmodifyStoryboard: %v\n", err.Error())
		return 0
	})
	luaRegister(l, "motifIsInherited", func(l *lua.LState) int {
		key := strings.ToLower(l.CheckString(1))
		l.Push(lua.LBool(sys.motif.inheritedKeys[key]))
		return 1
	})
	luaRegister(l, "motifScreen", func(l *lua.LState) int {
		l.Push(lua.LString(sys.motif.openScreen(normalizeSectionName(strArg(l, 1)), nil, nil)))
		return 1
	})
	luaRegister(l, "mouseActive", func(l *lua.LState) int {
		sys.pollDevices()
		l.Push(lua.LBool(sys.mouse.enabled() && sys.mouse.active))
		return 1
	})
	luaRegister(l, "mouseEnabled", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.mouse.enabled()))
		return 1
	})
	luaRegister(l, "mouseMoved", func(l *lua.LState) int {
		sys.pollDevices()
		l.Push(lua.LBool(sys.mouse.enabled() && sys.mouse.moved))
		return 1
	})
	luaRegister(l, "mouseOver", func(l *lua.LState) int {
		if !sys.mouse.enabled() {
			l.Push(lua.LFalse)
			return 1
		}
		previous := sys.captureAspectState()
		if sys.shouldComposeFullResolution() || sys.textInput.active {
			sys.restoreAspectState(sys.motifAspectState())
		}
		defer sys.restoreAspectState(previous)
		inside := false
		if ud, ok := l.Get(1).(*lua.LUserData); ok {
			switch v := ud.Value.(type) {
			case *Rect:
				r := *v
				if !nilArg(l, 2) {
					r.SetWindow([4]float32{float32(numArg(l, 2)), float32(numArg(l, 3)), float32(numArg(l, 4)), float32(numArg(l, 5))})
				}
				inside = sys.mouse.over(r.drawWindow())
				if clip, ok := l.Get(6).(*lua.LUserData); ok {
					if ts, ok := clip.Value.(*TextSprite); ok {
						inside = inside && sys.mouse.over(ts.drawWindow())
					}
				}
			case *Anim:
				inside = sys.mouse.overAnim(v, !nilArg(l, 2) && boolArg(l, 2))
			case *TextSprite:
				inside = sys.mouse.overText(v)
			}
		} else if item, ok := l.Get(1).(*lua.LTable); ok {
			inside = sys.mouse.overAnim(luaDrawAnim(item), !nilArg(l, 2) && boolArg(l, 2))
		} else if !nilArg(l, 1) {
			r := NewRect()
			r.SetLocalcoord(float32(numArg(l, 5)), float32(numArg(l, 6)))
			r.SetWindow([4]float32{float32(numArg(l, 1)), float32(numArg(l, 2)), float32(numArg(l, 3)), float32(numArg(l, 4))})
			inside = sys.mouse.over(r.drawWindow())
		}
		l.Push(lua.LBool(inside))
		return 1
	})
	luaRegister(l, "mousePress", func(l *lua.LState) int {
		players := actionPlayers(l)
		if len(players) == 0 {
			return 0
		}
		player := -1
		if len(players) == 1 {
			player = players[0]
		}
		action := actionTokens(l)
		if !sys.synchronizedInput() {
			sys.mouse.pressAction(action, player)
		} else {
			if len(players) == 1 && players[0] == -1 {
				players = sys.mouseSlots(-1)
			}
			for _, slot := range players {
				if mouse := sys.mouseForSlot(slot); mouse != nil {
					mouse.pressAction(action, slot)
				}
			}
		}
		return 0
	})
	luaRegister(l, "mouseSync", func(l *lua.LState) int {
		player := -1
		if !nilArg(l, 3) {
			player = int(numArg(l, 3))
		}
		target := numArg(l, 2)
		if math.IsNaN(target) || target < 0 || target > menuMouseMaxTarget || target != math.Trunc(target) {
			l.RaiseError("mouseSync target must be an integer from 0 to %d", menuMouseMaxTarget)
			return 0
		}
		context := strArg(l, 1)
		if !nilArg(l, 4) {
			context = "grid:" + strconv.Itoa(int(numArg(l, 4))) + ":" + context
		}
		value, moved, owner := sys.syncMouse(context, uint32(target), sys.mouseSlots(player))
		l.Push(lua.LNumber(value))
		l.Push(lua.LBool(moved))
		l.Push(lua.LNumber(owner))
		return 3
	})
	luaRegister(l, "mouseTake", func(l *lua.LState) int {
		var action []string
		tableArg(l, 1).ForEach(func(_ lua.LValue, v lua.LValue) {
			action = append(action, lua.LVAsString(v))
		})
		player := -1
		if !nilArg(l, 2) {
			player = int(numArg(l, 2))
		}
		taken := false
		if player == 0 {
			l.Push(lua.LFalse)
			return 1
		}
		if !sys.synchronizedInput() {
			taken = sys.mouse.take(action)
		} else {
			for _, slot := range sys.mouseSlots(player) {
				if mouse := sys.mouseForSlot(slot); mouse != nil {
					taken = mouse.take(action) || taken
				}
			}
		}
		l.Push(lua.LBool(taken))
		return 1
	})
	luaRegister(l, "netLoadingReady", func(l *lua.LState) int {
		if sys.netConnection == nil {
			l.Push(lua.LBool(true))
			return 1
		}
		ready, err := sys.netConnection.LoadingReady()
		if err != nil {
			l.Push(lua.LBool(false))
			return 1
		}
		l.Push(lua.LBool(ready))
		return 1
	})
	luaRegister(l, "netPlay", func(*lua.LState) int {
		l.Push(lua.LBool(sys.netplay()))
		return 1
	})
	luaRegister(l, "panicError", func(*lua.LState) int {
		l.RaiseError("%s", strArg(l, 1))
		return 0
	})
	luaRegister(l, "paused", func(*lua.LState) int {
		l.Push(lua.LBool(sys.paused && !sys.frameStepFlag))
		return 1
	})
	luaRegister(l, "playBgm", func(l *lua.LState) int {
		t := tableArg(l, 1)
		// Defaults
		var (
			bgm               string
			loop              int     = 1
			loopcount         int     = -1
			volume            int     = 100
			loopstart         int     = 0
			loopend           int     = 0
			startposition     int     = 0
			freqmul           float32 = 1.0
			hasNewBGM         bool
			volExplicit       bool
			interrupt         bool
			interruptExplicit bool
		)
		// If source exists, seed values from it first (explicit fields may override below).
		if tableHasKey(t, "source") {
			if v, ok := t.RawGetString("source").(lua.LString); ok {
				srcStr := string(v)
				parts := strings.SplitN(srcStr, ".", 2)
				key := ""
				if len(parts) > 1 {
					key = parts[1]
				}
				switch strings.ToLower(parts[0]) {
				case "stagedef":
					if sys.stage != nil && sys.stage.music != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.stage.music.Read(key, sys.stage.def)
						hasNewBGM = bgm != ""
					}
				case "stageparams":
					if sys.stage != nil && sys.stage.music != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.stage.si().music.Read(key, sys.stage.def)
						hasNewBGM = bgm != ""
					}
				case "launchparams":
					if sys.sel.music != nil && sys.stage != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.sel.music.Read(key, sys.stage.def)
						hasNewBGM = bgm != ""
					}
				case "motif":
					if sys.motif.Music != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.motif.Music.Read(key, sys.motif.Def)
						hasNewBGM = bgm != ""
					}
				case "match":
					if sys.debugWC != nil && sys.debugWC.gi().music != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.debugWC.gi().music.Read(key, sys.stage.def)
						hasNewBGM = bgm != ""
					}
				case "charparams":
					if sys.debugWC != nil && sys.debugWC.si().selectMusic != nil {
						bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.debugWC.si().selectMusic.Read(key, sys.debugWC.gi().def)
						hasNewBGM = bgm != ""
					}
				default:
					l.RaiseError("\nInvalid source origin: %v\n", parts[0])
				}
			} else {
				l.RaiseError("\nInvalid source value type: %v\n", fmt.Sprintf("%T", t.RawGetString("source")))
			}
		}
		// Explicit fields override source/defaults. Unknown keys error.
		t.ForEach(func(key, value lua.LValue) {
			k, ok := key.(lua.LString)
			if !ok {
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T", key))
			}
			switch strings.ToLower(string(k)) {
			case "source":
				// already handled
			case "bgm":
				if s, ok := value.(lua.LString); ok {
					bgm = string(s)
					if bgm != "" {
						bgm = SearchFile(bgm, []string{sys.motif.Def, "", "data/", "sound/"})
						hasNewBGM = true
					}
				} else {
					l.RaiseError("\nInvalid value for bgm: %v\n", fmt.Sprintf("%T", value))
				}
			case "loop":
				if n, ok := value.(lua.LNumber); ok {
					loop = int(n)
				} else {
					l.RaiseError("\nInvalid value for loop: %v\n", fmt.Sprintf("%T", value))
				}
			case "volume":
				if n, ok := value.(lua.LNumber); ok {
					volume, volExplicit = int(n), true
				} else {
					l.RaiseError("\nInvalid value for volume: %v\n", fmt.Sprintf("%T", value))
				}
			case "loopstart":
				if n, ok := value.(lua.LNumber); ok {
					loopstart = int(n)
				} else {
					l.RaiseError("\nInvalid value for loopstart: %v\n", fmt.Sprintf("%T", value))
				}
			case "loopend":
				if n, ok := value.(lua.LNumber); ok {
					loopend = int(n)
				} else {
					l.RaiseError("\nInvalid value for loopend: %v\n", fmt.Sprintf("%T", value))
				}
			case "startposition":
				if n, ok := value.(lua.LNumber); ok {
					startposition = int(n)
				} else {
					l.RaiseError("\nInvalid value for startposition: %v\n", fmt.Sprintf("%T", value))
				}
			case "freqmul":
				if n, ok := value.(lua.LNumber); ok {
					freqmul = float32(n)
				} else {
					l.RaiseError("\nInvalid value for freqmul: %v\n", fmt.Sprintf("%T", value))
				}
			case "loopcount":
				if n, ok := value.(lua.LNumber); ok {
					loopcount = int(n)
				} else {
					l.RaiseError("\nInvalid value for loopcount: %v\n", fmt.Sprintf("%T", value))
				}
			case "interrupt":
				interrupt = lua.LVAsBool(value)
				interruptExplicit = true
			default:
				l.RaiseError("\nInvalid table key: %v\n", k)
			}
		})
		// Compare against currently playing filename.
		same := false
		if bgm != "" && sys.bgm.filename != "" {
			same = (filepath.Clean(strings.ToLower(bgm)) == filepath.Clean(strings.ToLower(sys.bgm.filename)))
		}
		// If an interrupt was explicitly requested, it must stop the currently playing music even when the requested BGM is undefined/empty.
		// The only time music should persist is when the "new" BGM resolves to the same file as the currently playing one.
		if interruptExplicit && interrupt && !same {
			if hasNewBGM && bgm != "" {
				sys.bgm.Open(bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount)
			} else {
				sys.bgm.Stop()
			}
			return 0
		}
		// If the requested BGM is the same as the current one, never restart it.
		if same {
			if volExplicit {
				sys.bgm.bgmVolume = int(Min(int32(volume), int32(sys.cfg.Sound.MaxBGMVolume)))
				sys.bgm.UpdateVolume()
			}
			return 0
		}
		// Otherwise, apply if a new BGM is set. If interrupt wasn't explicitly provided, default to interrupting when switching to a different track.
		if hasNewBGM && bgm != "" {
			if !interruptExplicit {
				interrupt = true
			}
			if interrupt {
				sys.bgm.Open(bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount)
			} else if volExplicit {
				sys.bgm.bgmVolume = int(Min(int32(volume), int32(sys.cfg.Sound.MaxBGMVolume)))
				sys.bgm.UpdateVolume()
			}
		} else if volExplicit {
			// No new BGM, volume-only update only
			sys.bgm.bgmVolume = int(Min(int32(volume), int32(sys.cfg.Sound.MaxBGMVolume)))
			sys.bgm.UpdateVolume()
		}
		return 0
	})
	luaRegister(l, "playerBufReset", func(*lua.LState) int {
		if !nilArg(l, 1) {
			pn := int(numArg(l, 1))
			if pn < 1 || pn > len(sys.chars) || len(sys.chars[pn-1]) == 0 {
				return 0
			}
			for j := range sys.chars[pn-1][0].cmd {
				sys.chars[pn-1][0].cmd[j].BufReset()
				sys.chars[pn-1][0].setASF(ASF_nohardcodedkeys, true)
			}
		} else {
			for _, p := range sys.chars {
				if len(p) > 0 {
					for j := range p[0].cmd {
						p[0].cmd[j].BufReset()
						p[0].setASF(ASF_nohardcodedkeys, true)
					}
				}
			}
		}
		return 0
	})
	luaRegister(l, "playerVariables", func(l *lua.LState) int {
		idValue := numArg(l, 1)
		if math.IsNaN(idValue) || math.IsInf(idValue, 0) || idValue < 0 ||
			idValue >= 2147483648 || math.Trunc(idValue) != idValue {
			l.Push(lua.LNil)
			return 1
		}
		c := sys.playerID(int32(idValue))
		if c == nil {
			l.Push(lua.LNil)
			return 1
		}

		newRow := func(key, value lua.LValue) *lua.LTable {
			row := l.NewTable()
			row.RawSetString("key", key)
			row.RawSetString("value", value)
			return row
		}
		toNumber := func(n float64) lua.LValue {
			if math.IsNaN(n) {
				return lua.LString("(NaN)")
			}
			if math.IsInf(n, 1) {
				return lua.LString("(Inf)")
			}
			if math.IsInf(n, -1) {
				return lua.LString("(-Inf)")
			}
			return lua.LNumber(n)
		}
		toRows := func(keys []int32, valueAt func(int32) lua.LValue) *lua.LTable {
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			rows := l.NewTable()
			for _, key := range keys {
				rows.Append(newRow(lua.LNumber(key), valueAt(key)))
			}
			return rows
		}
		out := l.NewTable()

		intKeys := make([]int32, 0, len(c.cnsvar))
		for key := range c.cnsvar {
			intKeys = append(intKeys, key)
		}
		out.RawSetString("cnsvar", toRows(intKeys, func(key int32) lua.LValue {
			return lua.LNumber(c.cnsvar[key])
		}))

		floatKeys := make([]int32, 0, len(c.cnsfvar))
		for key := range c.cnsfvar {
			floatKeys = append(floatKeys, key)
		}
		out.RawSetString("cnsfvar", toRows(floatKeys, func(key int32) lua.LValue {
			return toNumber(float64(c.cnsfvar[key]))
		}))

		sysIntKeys := make([]int32, 0, len(c.cnssysvar))
		for key := range c.cnssysvar {
			sysIntKeys = append(sysIntKeys, key)
		}
		out.RawSetString("sysvar", toRows(sysIntKeys, func(key int32) lua.LValue {
			return lua.LNumber(c.cnssysvar[key])
		}))

		sysFloatKeys := make([]int32, 0, len(c.cnssysfvar))
		for key := range c.cnssysfvar {
			sysFloatKeys = append(sysFloatKeys, key)
		}
		out.RawSetString("sysfvar", toRows(sysFloatKeys, func(key int32) lua.LValue {
			return toNumber(float64(c.cnssysfvar[key]))
		}))

		mapKeys := make([]string, 0, len(c.mapArray))
		for key := range c.mapArray {
			mapKeys = append(mapKeys, key)
		}
		sort.Strings(mapKeys)
		mapRows := l.NewTable()
		for _, key := range mapKeys {
			entry := c.mapArray[key]
			var value lua.LValue
			switch entry.Type {
			case VT_String:
				value = lua.LString(entry.Str)
			case VT_Bool:
				value = lua.LBool(entry.Num != 0)
			case VT_None:
				value = lua.LNumber(0)
			case VT_Undefined:
				value = lua.LString("(Undefined)")
			default:
				value = toNumber(entry.Num)
			}
			mapRows.Append(newRow(lua.LString(key), value))
		}
		out.RawSetString("map", mapRows)
		l.Push(out)
		return 1
	})
	luaRegister(l, "playSnd", func(l *lua.LState) int {
		params := newPlaySndParams()
		params.sourceID = sys.debugWC.id
		params.localScale = sys.debugWC.localscl

		var lp bool

		if !nilArg(l, 1) {
			params.group = int32(numArg(l, 1))
		}
		if !nilArg(l, 2) {
			params.number = int32(numArg(l, 2))
		}
		if !nilArg(l, 3) {
			params.volume = int32(numArg(l, 3))
		}
		if !nilArg(l, 4) {
			if boolArg(l, 4) {
				params.ffx = "f"
			}
		}
		if !nilArg(l, 5) {
			params.channel = int32(numArg(l, 5))
		}
		if !nilArg(l, 6) {
			params.lowPriority = boolArg(l, 6)
		}
		if !nilArg(l, 7) {
			params.freqMul = float32(numArg(l, 7))
		}
		if !nilArg(l, 8) {
			lp = boolArg(l, 8)
		}
		if !nilArg(l, 9) {
			params.pan = float32(numArg(l, 9))
		}
		if !nilArg(l, 10) {
			params.priority = int32(numArg(l, 10))
		}
		if !nilArg(l, 11) {
			params.loopStart = int(numArg(l, 11))
		}
		if !nilArg(l, 12) {
			params.loopEnd = int(numArg(l, 12))
		}
		if !nilArg(l, 13) {
			params.startPosition = int(numArg(l, 13))
		}
		if !nilArg(l, 14) {
			params.loopCount = int32(numArg(l, 14))
		}
		if !nilArg(l, 15) {
			params.stopOnGetHit = boolArg(l, 15)
		}
		if !nilArg(l, 16) {
			params.stopOnChangeState = boolArg(l, 16)
		}

		// If loopcount is 0, use the loop parameter
		if params.loopCount == 0 {
			if lp {
				params.loopCount = -1
			}
		}

		sys.debugWC.playSound(params)
		return 0
	})
	luaRegister(l, "postMatch", func(*lua.LState) int {
		l.Push(lua.LBool(sys.postMatchFlg))
		return 1
	})
	luaRegister(l, "preloadListChar", func(*lua.LState) int {
		if !nilArg(l, 2) {
			sys.sel.charSpritePreload[[...]uint16{uint16(numArg(l, 1)), uint16(numArg(l, 2))}] = true
		} else {
			sys.sel.charAnimPreload[int32(numArg(l, 1))] = true
		}
		return 0
	})
	luaRegister(l, "preloadListStage", func(*lua.LState) int {
		if !nilArg(l, 2) {
			sys.sel.stageSpritePreload[[...]uint16{uint16(numArg(l, 1)), uint16(numArg(l, 2))}] = true
		} else {
			sys.sel.stageAnimPreload[int32(numArg(l, 1))] = true
		}
		return 0
	})
	luaRegister(l, "printConsole", func(l *lua.LState) int {
		if !nilArg(l, 2) && boolArg(l, 2) && len(sys.consoleText) > 0 {
			sys.consoleText[len(sys.consoleText)-1] += strArg(l, 1)
		} else {
			sys.appendToConsole(strArg(l, 1))
		}
		fmt.Println(strArg(l, 1))
		return 0
	})
	luaRegister(l, "puts", func(*lua.LState) int {
		fmt.Println(strArg(l, 1))
		return 0
	})
	luaRegister(l, "readTeamAhead", func(*lua.LState) int {
		sys.loader.readTeamAhead(int(numArg(l, 1))-1, int(numArg(l, 2)))
		return 0
	})
	luaRegister(l, "rectDebug", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		str := ""
		if !nilArg(l, 2) {
			str = strArg(l, 2)
		}
		fmt.Printf("%s *Rect=%p %+v\n", str, r, *r)
		return 0
	})
	luaRegister(l, "rectDraw", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		layer := r.layerno
		if !nilArg(l, 2) {
			layer = int16(numArg(l, 2))
		}
		//r.Draw(layer)
		rSnap := *r
		layerLocal := layer
		sys.luaQueueLayerDraw(int(layerLocal), func() {
			(&rSnap).Draw(layerLocal)
		})
		return 0
	})
	luaRegister(l, "rectNew", func(*lua.LState) int {
		rect := NewRect()
		l.Push(newUserData(l, rect))
		return 1
	})
	luaRegister(l, "rectReset", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.Reset()
		return 0
	})
	luaRegister(l, "rectSetAlpha", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.SetAlpha([2]int32{int32(numArg(l, 2)), int32(numArg(l, 3))})
		return 0
	})
	luaRegister(l, "rectSetAlphaPulse", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.SetAlphaPulse(int32(numArg(l, 2)), int32(numArg(l, 3)), int32(numArg(l, 4)))
		return 0
	})
	luaRegister(l, "rectSetColor", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.SetColor([3]int32{int32(numArg(l, 2)), int32(numArg(l, 3)), int32(numArg(l, 4))})
		return 0
	})
	luaRegister(l, "rectSetLayerno", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.layerno = int16(numArg(l, 2))
		return 0
	})
	luaRegister(l, "rectSetLocalcoord", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.SetLocalcoord(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "rectSetTrans", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		tt, _ := transBlend(strArg(l, 2), nil)
		r.SetTrans(tt)
		if !nilArg(l, 3) {
			r.SetAlpha([2]int32{int32(numArg(l, 3)), int32(numArg(l, 4))})
		}
		return 0
	})
	luaRegister(l, "rectSetWindow", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.SetWindow([4]float32{float32(numArg(l, 2)), float32(numArg(l, 3)), float32(numArg(l, 4)), float32(numArg(l, 5))})
		return 0
	})
	luaRegister(l, "rectUpdate", func(*lua.LState) int {
		r, ok := toUserData(l, 1).(*Rect)
		if !ok {
			userDataError(l, 1, r)
		}
		r.Update()
		return 0
	})
	luaRegister(l, "refresh", func(*lua.LState) int {
		sys.tickSound()
		if !sys.frameSkip {
			sys.luaFlushDrawQueue()
			if sys.motif.fadeOut.isActive() {
				sys.motif.fadeOut.draw()
			} else if sys.motif.fadeIn.isActive() {
				sys.motif.fadeIn.draw()
			}
			sys.textInput.draw()
			sys.mouse.drawCursor()
		} else {
			// On skipped frames, discard queued draws to avoid buildup.
			sys.luaDiscardDrawQueue()
		}
		// Advance motif fades every logical UI frame, even on skipped frames.
		if sys.motif.fadeOut.isActive() {
			sys.motif.fadeOut.step()
		} else if sys.motif.fadeIn.isActive() {
			sys.motif.fadeIn.step()
		}
		if sys.motif.bezelActive() {
			sys.motif.Bezel.AnimData.Update(false)
		}
		sys.stepCommandLists()
		sys.uiFrameCounter++
		if !sys.update() {
			l.RaiseError("<game end>")
		}
		return 0
	})
	luaRegister(l, "reload", func(*lua.LState) int {
		sys.reloadFlg = true
		for i := range sys.reloadCharSlot {
			sys.reloadCharSlot[i] = true
		}
		sys.reloadStageFlg = true
		sys.reloadFightScreenFlg = true
		return 0
	})
	luaRegister(l, "remapInput", func(l *lua.LState) int {
		src, dst := int(numArg(l, 1)), int(numArg(l, 2))
		if src < 1 || src > len(sys.inputRemap) ||
			dst < 0 || dst > len(sys.inputRemap) {
			l.RaiseError("\nInvalid player number: %v, %v\n", src, dst)
		}
		sys.inputRemap[src-1] = dst - 1
		return 0
	})
	luaRegister(l, "removeDizzy", func(*lua.LState) int {
		sys.debugWC.setSCF(SCF_dizzy, false)
		return 0
	})
	luaRegister(l, "replayRecord", func(*lua.LState) int {
		nc := sys.inputConnection()
		if nc != nil {
			if f := createReplayFile(strArg(l, 1)); f != nil {
				nc.stopRecording()
				nc.recording = f
			}
		}
		return 0
	})
	luaRegister(l, "replayStop", func(*lua.LState) int {
		nc := sys.inputConnection()
		if nc != nil {
			nc.stopRecording()
		}
		return 0
	})
	luaRegister(l, "resetAILevel", func(l *lua.LState) int {
		for i := range sys.aiLevel {
			sys.aiLevel[i] = 0
		}
		return 0
	})
	luaRegister(l, "resetGameParams", func(*lua.LState) int {
		if sys.sel.gameParams == nil {
			sys.sel.gameParams = newGameParamsFromMotif(&sys.motif)
		} else {
			sys.sel.gameParams.ResetFromMotif(&sys.motif)
		}
		return 0
	})
	luaRegister(l, "resetGameStats", func(*lua.LState) int {
		sys.statsLog.reset()
		sys.continueFlg = false
		sys.persistRoundCount = 0
		return 0
	})
	luaRegister(l, "resetKey", func(*lua.LState) int {
		sys.keyInput = KeyUnknown
		return 0
	})
	luaRegister(l, "resetMatchData", func(*lua.LState) int {
		sys.resetMatchData(boolArg(l, 1))
		return 0
	})
	luaRegister(l, "resetRemapInput", func(l *lua.LState) int {
		sys.resetRemapInput()
		return 0
	})
	luaRegister(l, "resetRound", func(*lua.LState) int {
		sys.roundResetFlg = true
		sys.roundResetMatchStart = true
		return 0
	})
	luaRegister(l, "resetScore", func(*lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.scorePoints[tn-1] = 0
		return 0
	})
	luaRegister(l, "resetTokenGuard", func(*lua.LState) int {
		sys.uiResetTokenGuard()
		return 0
	})
	luaRegister(l, "resetVersusStats", func(*lua.LState) int {
		sys.versusStats = VersusStats{}
		return 0
	})
	luaRegister(l, "resolveCharDef", func(l *lua.LState) int {
		if p, _ := resolveCharDef(strArg(l, 1)); p != "" {
			l.Push(lua.LString(p))
			return 1
		}
		return 0
	})
	luaRegister(l, "resolveStageDef", func(l *lua.LState) int {
		if p, err := resolveStageDef(strArg(l, 1)); err == nil {
			l.Push(lua.LString(p))
			return 1
		}
		return 0
	})
	luaRegister(l, "restartGame", func(l *lua.LState) int {
		if runtime.GOOS == "android" || runtime.GOOS == "ios" {
			l.Push(lua.LFalse)
			l.Push(lua.LString("restarting is not supported on this platform"))
			return 2
		}
		exe, err := os.Executable()
		if err == nil {
			cmd := exec.Command(exe, os.Args[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			// Config, motif and shader paths are relative to the working directory.
			cmd.Dir, err = os.Getwd()
			if err == nil {
				err = cmd.Start()
			}
		}
		if err != nil {
			l.Push(lua.LFalse)
			l.Push(lua.LString(err.Error()))
			return 2
		}
		handleExit()
		return 0
	})
	luaRegister(l, "roundOver", func(*lua.LState) int {
		l.Push(lua.LBool(sys.roundOver()))
		return 1
	})
	luaRegister(l, "roundStart", func(*lua.LState) int {
		l.Push(lua.LBool(sys.tickCount == 1))
		return 1
	})
	luaRegister(l, "runHiscore", func(*lua.LState) int {
		if !sys.paused || sys.frameStepFlag {
			if !sys.motif.hi.initialized {
				var mode string
				var place, endtime int32
				var nofade, nobgs, nooverlay bool
				if !nilArg(l, 1) {
					mode = strArg(l, 1)
				}
				if !nilArg(l, 2) {
					place = int32(numArg(l, 2))
				}
				if !nilArg(l, 3) {
					endtime = int32(numArg(l, 3))
				}
				if !nilArg(l, 4) {
					nofade = boolArg(l, 4)
				}
				if !nilArg(l, 5) {
					nobgs = boolArg(l, 5)
				}
				if !nilArg(l, 6) {
					nooverlay = boolArg(l, 6)
				}
				sys.motif.hi.init(&sys.motif, mode, place, endtime, nofade, nobgs, nooverlay)
			}
			if sys.motif.hi.active {
				sys.motif.hi.step(&sys.motif)
			}
		}
		if sys.motif.hi.active && !sys.frameSkip {
			sys.motif.hi.draw(&sys.motif, 0)
			sys.motif.hi.draw(&sys.motif, 1)
			sys.motif.hi.draw(&sys.motif, 2)
		}
		l.Push(lua.LBool(sys.motif.hi.active))
		return 1
	})
	luaRegister(l, "runStateController", func(l *lua.LState) int {
		id := int32(numArg(l, 1))
		src := strArg(l, 2)

		target := sys.playerID(id)
		if target == nil {
			l.Push(lua.LBool(false))
			l.Push(lua.LString(fmt.Sprintf(
				"runStateController: player ID %d does not exist", id,
			)))
			return 2
		}

		if err := runStateController(target, src); err != nil {
			l.Push(lua.LBool(false))
			l.Push(lua.LString(err.Error()))
			return 2
		}

		l.Push(lua.LBool(true))
		l.Push(lua.LNil)
		return 2
	})
	luaRegister(l, "runStoryboard", func(*lua.LState) int {
		if !sys.paused || sys.frameStepFlag {
			if sys.storyboard.IniFile != nil && !sys.storyboard.initialized {
				sys.storyboard.init()
			}
			if sys.storyboard.active {
				sys.storyboard.step()
			}
		}
		if sys.storyboard.active && !sys.frameSkip {
			sys.storyboard.draw(0)
			sys.storyboard.draw(1)
			sys.storyboard.draw(2)
		}
		l.Push(lua.LBool(sys.storyboard.active))
		return 1
	})
	luaRegister(l, "saveGameOption", func(l *lua.LState) int {
		path := sys.cfg.Def
		if !nilArg(l, 1) {
			path = strArg(l, 1)
		}
		if err := sys.cfg.Save(path); err != nil {
			l.RaiseError("\nsaveGameOption: %v\n", err.Error())
		}
		return 0
	})
	luaRegister(l, "saveIni", func(l *lua.LState) int {
		tbl := tableArg(l, 1)
		if tbl == nil {
			l.RaiseError("saveIni: expected table as first argument")
			return 0
		}

		def := strArg(l, 2)
		if def == "" {
			l.RaiseError("saveIni: expected ini filename")
			return 0
		}

		iniFile, err := luaTableToIniFile(tbl)
		if err != nil {
			l.RaiseError("%v", err)
			return 0
		}

		if dir := filepath.Dir(def); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				l.RaiseError("saveIni: mkdir %s: %v", dir, err)
			}
		}
		if err := iniFile.SaveTo(def); err != nil {
			l.RaiseError("saveIni: write %s: %v", def, err)
		}
		return 0
	})
	luaRegister(l, "saveState", func(*lua.LState) int {
		sys.saveStateFlag = true
		return 0
	})
	luaRegister(l, "screenshot", func(*lua.LState) int {
		if !sys.isTakingScreenshot {
			sys.isTakingScreenshot = true
		}
		return 0
	})
	luaRegister(l, "searchFile", func(l *lua.LState) int {
		var dirs []string
		tableArg(l, 2).ForEach(func(key, value lua.LValue) {
			dirs = append(dirs, lua.LVAsString(value))
		})
		l.Push(lua.LString(SearchFile(strArg(l, 1), dirs)))
		return 1
	})
	luaRegister(l, "selectChar", func(l *lua.LState) int {
		cn := int(numArg(l, 2))
		if cn < 0 || cn >= len(sys.sel.charlist) {
			l.RaiseError("\nInvalid char ref: %v\n", cn)
		}
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("%v\nInvalid team side: %v\n", sys.sel.GetChar(cn).def, tn)
		}
		pl := int(numArg(l, 3))
		if pl < 1 || pl > sys.cfg.Config.PaletteMax {
			l.RaiseError("%v\nInvalid palette: %v\n", sys.sel.GetChar(cn).def, pl)
		}
		var ret int
		if sys.sel.AddSelectedChar(tn-1, cn, pl) {
			if !nilArg(l, 4) {
				if s, ok := l.Get(4).(lua.LString); ok {
					str := strings.TrimSpace(string(s))
					if str != "" {
						entries := SplitAndTrim(str, ",")
						sys.selMutex.Lock()
						if sys.sel.gameParams == nil {
							sys.sel.gameParams = newGameParamsFromMotif(&sys.motif)
						}
						sys.sel.gameParams.AppendParams(entries)
						sys.selMutex.Unlock()
					}
				}
			}
			// Snapshot selection-dependent values under selMutex to avoid races with BG loader.
			sys.selMutex.RLock()
			tm := sys.tmode[tn-1]
			selLen := len(sys.sel.selected[tn-1])
			nSim := sys.numSimul[tn-1]
			nTurns := sys.numTurns[tn-1]
			sys.selMutex.RUnlock()
			switch tm {
			case TM_Single:
				ret = 2
			case TM_Simul:
				if selLen >= int(nSim) {
					ret = 2
				} else {
					ret = 1
				}
			case TM_Turns:
				if selLen >= int(nTurns) {
					ret = 2
				} else {
					ret = 1
				}
			case TM_Tag:
				if selLen >= int(nSim) {
					ret = 2
				} else {
					ret = 1
				}
			}
		}
		l.Push(lua.LNumber(ret))
		return 1
	})
	luaRegister(l, "selectStage", func(*lua.LState) int {
		sn := int(numArg(l, 1))
		if sn < 0 || sn > len(sys.sel.stagelist) {
			l.RaiseError("\nInvalid stage ref: %v\n", sn)
		}
		sys.sel.SelectStage(sn)
		return 0
	})
	luaRegister(l, "selectStart", func(l *lua.LState) int {
		sys.sel.ClearSelected()
		sys.loadStart()
		return 0
	})
	luaRegister(l, "selfState", func(*lua.LState) int {
		sys.debugWC.selfState(int32(numArg(l, 1)), -1, -1, 1, "")
		return 0
	})
	luaRegister(l, "setAccel", func(*lua.LState) int {
		sys.debugAccel = float32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setAILevel", func(*lua.LState) int {
		sys.debugWC.setAILevel(Clamp(float32(numArg(l, 1)), 0, 8))
		return 0
	})
	luaRegister(l, "setCom", func(*lua.LState) int {
		pn := int(numArg(l, 1))
		if pn < 1 || pn > MaxPlayerNo {
			l.RaiseError("\nInvalid player number: %v\n", pn)
		}
		sys.aiLevel[pn-1] = Clamp(float32(numArg(l, 2)), 0, 8)
		return 0
	})
	luaRegister(l, "setConsecutiveWins", func(l *lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.consecutiveWins[tn-1] = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "setCredits", func(*lua.LState) int {
		sys.credits = int32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setDizzyPoints", func(*lua.LState) int {
		sys.debugWC.dizzyPointsSet(int32(numArg(l, 1)))
		return 0
	})
	luaRegister(l, "setFightScreenElements", func(*lua.LState) int {
		tableArg(l, 1).ForEach(func(key, value lua.LValue) {
			switch k := key.(type) {
			case lua.LString:
				switch strings.ToLower(string(k)) {
				case "active": // enabled by default
					sys.fightScreen.active = lua.LVAsBool(value)
				case "bars": // enabled by default
					sys.fightScreen.bars = lua.LVAsBool(value)
				case "guardbar": // enabled depending on config.ini
					sys.fightScreen.guardbar = lua.LVAsBool(value)
				case "hidebars": // enabled depending on [Dialogue Info] motif settings
					sys.fightScreen.hidebars = lua.LVAsBool(value)
				case "match":
					sys.fightScreen.match.active = lua.LVAsBool(value)
				case "mode": // enabled by default
					sys.fightScreen.mode = lua.LVAsBool(value)
				case "p1ailevel":
					sys.fightScreen.aiLevels[0].active = lua.LVAsBool(value)
				case "p1score":
					sys.fightScreen.scores[0].active = lua.LVAsBool(value)
				case "p1wincount":
					sys.fightScreen.winCounts[0].active = lua.LVAsBool(value)
				case "p2ailevel":
					sys.fightScreen.aiLevels[1].active = lua.LVAsBool(value)
				case "p2score":
					sys.fightScreen.scores[1].active = lua.LVAsBool(value)
				case "p2wincount":
					sys.fightScreen.winCounts[1].active = lua.LVAsBool(value)
				case "redlifebar": // enabled depending on config.ini
					sys.fightScreen.redlifebar = lua.LVAsBool(value)
				case "stunbar": // enabled depending on config.ini
					sys.fightScreen.stunbar = lua.LVAsBool(value)
				case "timer":
					sys.fightScreen.timer.active = lua.LVAsBool(value)
				default:
					l.RaiseError("\nInvalid table key: %v\n", k)
				}
			default:
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", key))
			}
		})
		// elements enabled via fight.def, depending on game mode
		if _, ok := sys.fightScreen.match.enabled[sys.gameMode]; ok {
			sys.fightScreen.match.active = sys.fightScreen.match.enabled[sys.gameMode]
		}
		for side, v := range sys.fightScreen.aiLevels {
			if enabled, ok := sys.fightScreen.aiLevels[side^sys.runSideIndex()].enabled[sys.gameMode]; ok {
				v.active = enabled
			}
		}
		for side, v := range sys.fightScreen.scores {
			if enabled, ok := sys.fightScreen.scores[side^sys.runSideIndex()].enabled[sys.gameMode]; ok {
				v.active = enabled
			}
		}
		for side, v := range sys.fightScreen.winCounts {
			if enabled, ok := sys.fightScreen.winCounts[side^sys.runSideIndex()].enabled[sys.gameMode]; ok {
				v.active = enabled
			}
		}
		if _, ok := sys.fightScreen.timer.enabled[sys.gameMode]; ok {
			sys.fightScreen.timer.active = sys.fightScreen.timer.enabled[sys.gameMode]
		}
		return 0
	})
	luaRegister(l, "setFightScreenScore", func(*lua.LState) int {
		sys.scoreStart[0] = float32(numArg(l, 1))
		if !nilArg(l, 2) {
			sys.scoreStart[1] = float32(numArg(l, 2))
		}
		return 0
	})
	luaRegister(l, "setFightScreenTimer", func(*lua.LState) int {
		sys.timerStart = int32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setGameMode", func(*lua.LState) int {
		sys.gameMode = strArg(l, 1)
		return 0
	})
	luaRegister(l, "setGameSpeed", func(*lua.LState) int {
		sys.cfg.Options.GameSpeed = int(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setGameStatsJson", func(l *lua.LState) int {
		var s GameStatsSnapshot
		if err := json.Unmarshal([]byte(strArg(l, 1)), &s); err != nil {
			l.RaiseError("setGameStatsJson: %v", err)
			return 0
		}
		sys.statsLog = s.StatsLog
		sys.continueFlg = s.ContinueFlg
		sys.persistRoundCount = s.PersistRoundCount
		return 0
	})
	luaRegister(l, "setGuardPoints", func(*lua.LState) int {
		sys.debugWC.guardPointsSet(int32(numArg(l, 1)))
		return 0
	})
	luaRegister(l, "setHomeTeam", func(l *lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.home = tn - 1
		return 0
	})
	luaRegister(l, "setLife", func(*lua.LState) int {
		if sys.debugWC.alive() {
			sys.debugWC.lifeSet(int32(numArg(l, 1)))
		}
		return 0
	})
	luaRegister(l, "setMatchMaxDrawGames", func(l *lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.maxDraws[tn-1] = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "setMatchNo", func(l *lua.LState) int {
		sys.matchNo = int32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setMatchWins", func(l *lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.matchWins[tn-1] = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "setMotifElements", func(*lua.LState) int {
		tableArg(l, 1).ForEach(func(key, value lua.LValue) {
			switch k := key.(type) {
			case lua.LString:
				switch strings.ToLower(string(k)) {
				case "challenger":
					sys.motif.ch.enabled = lua.LVAsBool(value)
				case "continuescreen":
					sys.motif.co.enabled = lua.LVAsBool(value)
				case "demo":
					sys.motif.de.enabled = lua.LVAsBool(value)
				case "dialogue":
					sys.motif.di.enabled = lua.LVAsBool(value)
				case "hiscore":
					sys.motif.hi.enabled = lua.LVAsBool(value)
				case "losescreen":
					sys.motif.wi.loseEnabled = lua.LVAsBool(value)
				case "vsscreen":
				case "vsmatchno":
				case "victoryscreen":
					sys.motif.vi.enabled = lua.LVAsBool(value)
				case "winscreen":
					sys.motif.wi.winEnabled = lua.LVAsBool(value)
				case "menu":
					sys.motif.me.enabled = lua.LVAsBool(value)
				default:
					l.RaiseError("\nInvalid table key: %v\n", k)
				}
			default:
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", key))
			}
		})
		return 0
	})
	luaRegister(l, "setPower", func(*lua.LState) int {
		sys.debugWC.setPower(int32(numArg(l, 1)))
		return 0
	})
	luaRegister(l, "setRedLife", func(*lua.LState) int {
		sys.debugWC.redLifeSet(int32(numArg(l, 1)))
		return 0
	})
	luaRegister(l, "setRoundTime", func(l *lua.LState) int {
		t := int32(numArg(l, 1))
		// Since legacy mode rounds down the timer, we must add an offset just under one count to compensate
		// This is also how Mugen handles it
		if t > 0 && sys.cfg.Config.LegacyTime {
			t += sys.curFramesPerCount - 1
		}
		sys.maxRoundTime = t
		return 0
	})
	luaRegister(l, "setRunSide", func(l *lua.LState) int {
		side := int(numArg(l, 1))
		if side < 1 || side > 2 {
			l.RaiseError("invalid run side: %d", side)
		}
		sys.runSide = int32(side - 1)
		return 0
	})
	luaRegister(l, "setTeamMode", func(*lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		tm := TeamMode(numArg(l, 2))
		if tm < 0 || tm > TM_LAST {
			l.RaiseError("\nInvalid team mode: %v\n", tm)
		}
		nt := int32(numArg(l, 3))
		if nt < 1 || (tm != TM_Turns && nt > MaxSimul) {
			l.RaiseError("\nInvalid team size: %v\n", nt)
		}
		sys.selMutex.Lock()
		sys.sel.selected[tn-1] = nil
		//sys.sel.ocd[tn-1] = nil
		sys.tmode[tn-1] = tm
		if tm == TM_Turns {
			sys.numSimul[tn-1] = 1
		} else {
			sys.numSimul[tn-1] = nt
		}
		sys.numTurns[tn-1] = nt
		if (tm == TM_Simul || tm == TM_Tag) && nt == 1 {
			sys.tmode[tn-1] = TM_Single
		}
		sys.selMutex.Unlock()
		return 0
	})
	luaRegister(l, "setTime", func(*lua.LState) int {
		sys.curRoundTime = int32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setTimeFramesPerCount", func(l *lua.LState) int {
		sys.curFramesPerCount = int32(numArg(l, 1))
		return 0
	})
	luaRegister(l, "setWinCount", func(*lua.LState) int {
		tn := int(numArg(l, 1))
		if tn < 1 || tn > 2 {
			l.RaiseError("\nInvalid team side: %v\n", tn)
		}
		sys.fightScreen.winCounts[tn-1].wins = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "sffNew", func(l *lua.LState) int {
		if !nilArg(l, 1) {
			isActPal := false
			if l.GetTop() >= 2 {
				isActPal = boolArg(l, 2)
			}
			sff, err := loadSff(strArg(l, 1), SffTypeOther, true, isActPal)
			if err != nil {
				l.RaiseError("\nCan't load %v: %v\n", strArg(l, 1), err.Error())
			}
			sys.runMainThreadTask()
			l.Push(newUserData(l, sff))
		} else {
			l.Push(newUserData(l, newSff(SffTypeOther)))
		}
		return 1
	})
	luaRegister(l, "shutdown", func(*lua.LState) int {
		l.Push(lua.LBool(sys.gameEnd))
		return 1
	})
	luaRegister(l, "sleep", func(l *lua.LState) int {
		time.Sleep(time.Duration((numArg(l, 1))) * time.Second)
		return 0
	})
	luaRegister(l, "sndNew", func(l *lua.LState) int {
		snd, err := LoadSnd(strArg(l, 1))
		if err != nil {
			l.RaiseError("\nCan't load %v: %v\n", strArg(l, 1), err.Error())
		}
		l.Push(newUserData(l, snd))
		return 1
	})
	luaRegister(l, "sndPlay", func(l *lua.LState) int {
		s, ok := toUserData(l, 1).(*Snd)
		if !ok {
			userDataError(l, 1, s)
		}
		volumescale := int32(100)
		if !nilArg(l, 4) {
			volumescale = int32(numArg(l, 4))
		}
		var pan float32
		if !nilArg(l, 5) {
			pan = float32(numArg(l, 5))
		}
		var loopstart, loopend, startposition int
		if !nilArg(l, 6) {
			loopstart = int(numArg(l, 6))
		}
		if !nilArg(l, 7) {
			loopend = int(numArg(l, 7))
		}
		if !nilArg(l, 8) {
			startposition = int(numArg(l, 8))
		}
		keepOnMatchEnd := false
		if !nilArg(l, 9) {
			keepOnMatchEnd = boolArg(l, 9)
		}
		s.play([...]int32{int32(numArg(l, 2)), int32(numArg(l, 3))}, volumescale, pan, loopstart, loopend, startposition, keepOnMatchEnd)
		return 0
	})
	luaRegister(l, "sndPlaying", func(*lua.LState) int {
		s, ok := toUserData(l, 1).(*Snd)
		if !ok {
			userDataError(l, 1, s)
		}
		var f bool
		if w := s.Get([...]int32{int32(numArg(l, 2)), int32(numArg(l, 3))}); w != nil {
			f = sys.soundChannels.IsPlaying(w)
		}
		l.Push(lua.LBool(f))
		return 1
	})
	luaRegister(l, "sndStop", func(l *lua.LState) int {
		s, ok := toUserData(l, 1).(*Snd)
		if !ok {
			userDataError(l, 1, s)
		}
		s.stop([...]int32{int32(numArg(l, 2)), int32(numArg(l, 3))})
		return 0
	})
	luaRegister(l, "startPreloads", func(*lua.LState) int {
		sys.sel.StartPreloads()
		return 0
	})
	luaRegister(l, "stopAllCharSounds", func(l *lua.LState) int {
		sys.stopAllCharSounds()
		return 0
	})
	luaRegister(l, "stopBgm", func(l *lua.LState) int {
		sys.bgm.Stop()
		return 0
	})
	luaRegister(l, "stopSnd", func(l *lua.LState) int {
		sys.charSoundChannels[sys.debugWC.playerNo].StopAll()
		return 0
	})
	luaRegister(l, "storyboardCanceled", func(l *lua.LState) int {
		l.Push(lua.LBool(sys.storyboard.canceled))
		return 1
	})
	luaRegister(l, "synchronize", func(*lua.LState) int {
		if err := sys.synchronize(); err != nil {
			if sys.sessionWarning != "" || sys.esc {
				l.Push(lua.LBool(false))
				return 1
			}
			l.RaiseError("%v", err)
		}
		l.Push(lua.LBool(true))
		return 1
	})
	luaRegister(l, "textImgAddPos", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.AddPos(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgAddText", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.text = fmt.Sprintf(ts.text+"%v", strArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgApplyVel", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		src, ok := toUserData(l, 2).(*TextSprite)
		if !ok {
			userDataError(l, 2, src)
		}
		ts.velocityInit = src.velocityInit
		ts.xvel, ts.yvel = src.xvel, src.yvel
		ts.vel = src.vel
		return 0
	})
	luaRegister(l, "textImgDebug", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		str := ""
		if !nilArg(l, 2) {
			str = strArg(l, 2)
		}
		fmt.Printf("%s *TextSprite=%p %+v\n", str, ts, *ts)
		return 0
	})
	luaRegister(l, "textImgDraw", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		layer := ts.layerno
		if !nilArg(l, 2) {
			layer = int16(numArg(l, 2))
		}
		//tsSnap := *ts
		tsSnap := ts.Copy()
		layerLocal := layer
		sys.luaQueueLayerDraw(int(layerLocal), func() {
			//(&tsSnap).Draw(layerLocal)
			tsSnap.Draw(layerLocal)
		})
		return 0
	})
	luaRegister(l, "textImgGetTextWidth", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		l.Push(lua.LNumber(ts.TextWidth(strArg(l, 2))))
		return 1
	})
	luaRegister(l, "textImgNew", func(*lua.LState) int {
		ts := NewTextSprite()
		l.Push(newUserData(l, ts))
		return 1
	})
	luaRegister(l, "textImgReset", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		// If no table provided reset everything.
		if nilArg(l, 2) {
			ts.Reset()
			return 0
		}
		// Apply actions as we encounter valid keys.
		tableArg(l, 2).ForEach(func(key, value lua.LValue) {
			switch v := value.(type) {
			case lua.LString:
				k := strings.ToLower(string(v))
				switch k {
				case "pos":
					ts.SetPos(ts.offsetInit[0], ts.offsetInit[1])
				case "scale":
					ts.SetScale(ts.scaleInit[0], ts.scaleInit[1])
				case "window":
					ts.SetWindow(ts.windowInit)
				case "velocity":
					ts.SetVelocity(ts.velocityInit[0], ts.velocityInit[1])
				case "text":
					ts.text = ts.textInit
				case "palfx":
					if ts.palfx != nil {
						ts.palfx.clear()
					}
				case "delay":
					ts.elapsedTicks = 0
				default:
					l.RaiseError("\nInvalid table key: %v\n", k)
				}
			default:
				l.RaiseError("\nInvalid table key type: %v\n", fmt.Sprintf("%T\n", value))
			}
		})
		return 0
	})
	luaRegister(l, "textImgSetAccel", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetAccel(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetAlign", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.align = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetAngle", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.rot.angle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetBank", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.bank = int32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetColor", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		// Default alpha to 255 for compatibility
		a := int32(255)
		if !nilArg(l, 5) {
			a = int32(Min(255, int(numArg(l, 5))))
		}
		ts.SetColor(int32(numArg(l, 2)), int32(numArg(l, 3)), int32(numArg(l, 4)), a)
		return 0
	})
	luaRegister(l, "textImgSetFocalLength", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.fLength = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetFont", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		fnt, ok2 := toUserData(l, 2).(*Fnt)
		if !ok2 {
			userDataError(l, 2, fnt)
		}
		ts.fnt = fnt
		return 0
	})
	luaRegister(l, "textImgSetFriction", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.friction[0] = float32(numArg(l, 2))
		ts.friction[1] = float32(numArg(l, 3))
		return 0
	})
	luaRegister(l, "textImgSetGlyphDevice", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.glyphDevice = int(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetLayerno", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.layerno = int16(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetLocalcoord", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetLocalcoord(int32(numArg(l, 2)), int32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetMaxDist", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetMaxDist(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetPos", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		x, y := ts.offsetInit[0], ts.offsetInit[1]
		if !nilArg(l, 2) {
			x = float32(numArg(l, 2))
		}
		if !nilArg(l, 3) {
			y = float32(numArg(l, 3))
		}
		ts.SetPos(x, y)
		return 0
	})
	luaRegister(l, "textImgSetProjection", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		switch l.Get(2).Type() {

		case lua.LTNumber:
			ts.projection = int32(numArg(l, 2))

		case lua.LTString:
			if p, ok := parseProjection(l.Get(2).String()); ok {
				ts.projection = int32(p)
			}
		}
		return 0
	})
	luaRegister(l, "textImgSetScale", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetScale(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetText", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.text = strArg(l, 2)
		if ts.textWrap != TW_none {
			ts.wrapText(ts.text, len([]rune(ts.text)))
		}
		return 0
	})
	luaRegister(l, "textImgSetTextDelay", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.textDelay = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetTextSpacing", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetTextSpacing(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetTextWrap", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		switch v := l.Get(2).(type) {
		case lua.LString, lua.LNumber:
			ts.SetTextWrap(v.String())
		default:
			ts.textWrap = TW_none
			if boolArg(l, 2) {
				ts.textWrap = TW_word
			}
		}
		return 0
	})
	luaRegister(l, "textImgSetTrans", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		var alpha []int32
		if !nilArg(l, 3) {
			alpha = []int32{int32(numArg(l, 3)), int32(numArg(l, 4))}
		}
		ts.trans, ts.alpha = transBlend(strArg(l, 2), alpha)
		return 0
	})
	luaRegister(l, "textImgSetVelocity", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetVelocity(float32(numArg(l, 2)), float32(numArg(l, 3)))
		return 0
	})
	luaRegister(l, "textImgSetWindow", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.SetWindow([4]float32{float32(numArg(l, 2)), float32(numArg(l, 3)), float32(numArg(l, 4)), float32(numArg(l, 5))})
		return 0
	})
	luaRegister(l, "textImgSetXAngle", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.rot.xangle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetXShear", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.xshear = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgSetYAngle", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.rot.yangle = float32(numArg(l, 2))
		return 0
	})
	luaRegister(l, "textImgUpdate", func(*lua.LState) int {
		ts, ok := toUserData(l, 1).(*TextSprite)
		if !ok {
			userDataError(l, 1, ts)
		}
		ts.Update()
		return 0
	})
	luaRegister(l, "textInputCancel", func(l *lua.LState) int {
		sys.textInput.finish(false)
		return 0
	})
	luaRegister(l, "textInputPoll", func(l *lua.LState) int {
		sys.textInput.step()
		l.Push(lua.LBool(!sys.textInput.active))
		l.Push(lua.LString(string(sys.textInput.value)))
		l.Push(lua.LBool(sys.textInput.accepted))
		return 3
	})
	luaRegister(l, "textInputStart", func(l *lua.LState) int {
		value, maximum := "", 0
		if !nilArg(l, 2) {
			value = strArg(l, 2)
		}
		if !nilArg(l, 3) {
			maximum = int(numArg(l, 3))
		}
		if err := sys.textInput.open(strArg(l, 1), value, maximum, 0); err != nil {
			l.RaiseError("%v", err)
		}
		return 0
	})
	luaRegister(l, "toggleClsnDisplay", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.clsnDisplay = boolArg(l, 1)
		} else {
			sys.clsnDisplay = !sys.clsnDisplay
		}
		return 0
	})
	luaRegister(l, "toggleDebugDisplay", func(*lua.LState) int {
		if !sys.debugModeAllowed() {
			return 0
		}
		// Shift+D behavior: just toggle without cycling players
		if !nilArg(l, 1) {
			sys.debugDisplay = !sys.debugDisplay
			return 0
		}
		// Ctrl+Shift+D behavior: cycle players in reverse order
		var reverse bool
		if !nilArg(l, 2) {
			reverse = boolArg(l, 2)
		}
		// Make a copy of creationOrder
		sorted := make([]*Char, len(sys.charList.creationOrder))
		copy(sorted, sys.charList.creationOrder)
		// Sort the copy by player number and ID
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].playerNo != sorted[j].playerNo {
				return sorted[i].playerNo < sorted[j].playerNo
			}
			return sorted[i].id < sorted[j].id
		})
		// Find reference char
		var nextChar *Char
		if sys.debugDisplay {
			// Cycle relative to the char currently shown
			// A stored ID goes stale on hard reset or when the target is clamped
			// https://github.com/ikemen-engine/Ikemen-GO/issues/4241
			var curID int32 = -1
			pn, hn := sys.debugRef[0], sys.debugRef[1]
			if pn >= 0 && pn < len(sys.chars) && hn >= 0 && hn < len(sys.chars[pn]) &&
				sys.chars[pn][hn] != nil {
				curID = sys.chars[pn][hn].id
			}
			if reverse {
				// Search backwards
				for i := len(sorted) - 1; i >= 0; i-- {
					c := sorted[i]
					isEarlierPlayer := c.playerNo < sys.debugRef[0]
					isSamePlayerLowerID := c.playerNo == sys.debugRef[0] && c.id < curID
					if isEarlierPlayer || isSamePlayerLowerID {
						nextChar = c
						break
					}
				}
			} else {
				// Search for the first character that comes after the current one
				for _, c := range sorted {
					isLaterPlayer := c.playerNo > sys.debugRef[0]
					isSamePlayerHigherID := c.playerNo == sys.debugRef[0] && c.id > curID
					if isLaterPlayer || isSamePlayerHigherID {
						nextChar = c
						break
					}
				}
			}
		} else if len(sorted) > 0 {
			// If display was off, start at the beginning of the sorted list
			if reverse {
				nextChar = sorted[len(sorted)-1]
			} else {
				nextChar = sorted[0]
			}
		}
		// Update debug reference or disable debug
		if nextChar != nil {
			sys.debugRef[0] = nextChar.playerNo
			sys.debugRef[1] = int(nextChar.helperIndex)
			sys.debugDisplay = true
		} else {
			// If no "next" character exists in the remainder of the list, reset and close
			sys.debugRef[0] = 0
			sys.debugRef[1] = 0
			sys.debugDisplay = false
		}
		return 0
	})
	luaRegister(l, "toggleFullscreen", func(*lua.LState) int {
		fs := !sys.window.fullscreen
		if !nilArg(l, 1) {
			fs = boolArg(l, 1)
		}
		if fs != sys.window.fullscreen {
			sys.window.toggleFullscreen()
		}
		return 0
	})
	luaRegister(l, "toggleLifebarDisplay", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.lifebarHide = boolArg(l, 1)
		} else {
			sys.lifebarHide = !sys.lifebarHide
		}
		return 0
	})
	luaRegister(l, "toggleMaxPowerMode", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.maxPowerMode = boolArg(l, 1)
		} else {
			sys.maxPowerMode = !sys.maxPowerMode
		}
		if sys.maxPowerMode {
			for _, c := range sys.chars {
				if len(c) > 0 {
					c[0].power = c[0].powerMax
				}
			}
		}
		return 0
	})
	luaRegister(l, "toggleNoSound", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.noCharSoundFlg = boolArg(l, 1)
		} else {
			sys.noCharSoundFlg = !sys.noCharSoundFlg
		}
		return 0
	})
	luaRegister(l, "togglePause", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.paused = boolArg(l, 1)
		} else {
			sys.paused = !sys.paused
		}
		return 0
	})
	luaRegister(l, "togglePlayer", func(*lua.LState) int {
		pn := int(numArg(l, 1))
		if pn < 1 || pn > len(sys.chars) || len(sys.chars[pn-1]) == 0 {
			return 0
		}
		for _, ch := range sys.chars[pn-1] {
			ch.setSCF(SCF_disabled, !ch.scf(SCF_disabled))
		}
		return 0
	})
	luaRegister(l, "toggleVSync", func(*lua.LState) int {
		if !nilArg(l, 1) {
			sys.cfg.Video.VSync = int(numArg(l, 1))
		} else if sys.cfg.Video.VSync == 0 {
			sys.cfg.Video.VSync = 1
		} else {
			sys.cfg.Video.VSync = 0
		}
		sys.window.SetSwapInterval(sys.cfg.Video.VSync)
		sys.appliedVideo.vsync = sys.cfg.Video.VSync
		return 0
	})
	luaRegister(l, "toggleWireframeDisplay", func(*lua.LState) int {
		if !sys.debugModeAllowed() {
			return 0
		}
		if !nilArg(l, 1) {
			sys.wireframeDisplay = boolArg(l, 1)
		} else {
			sys.wireframeDisplay = !sys.wireframeDisplay
		}
		return 0
	})
	luaRegister(l, "unloadMatch", func(*lua.LState) int {
		sys.unloadMatch()
		return 0
	})
	luaRegister(l, "updateVolume", func(l *lua.LState) int {
		sys.bgm.UpdateVolume()
		return 0
	})
	luaRegister(l, "validatePal", func(l *lua.LState) int {
		palReq := int(numArg(l, 1))
		charRef := int(numArg(l, 2))
		valid := sys.sel.ValidatePalette(charRef, palReq)
		l.Push(lua.LNumber(valid))
		return 1
	})
	luaRegister(l, "version", func(l *lua.LState) int {
		ver := fmt.Sprintf("%s - %s", Version, BuildTime)
		l.Push(lua.LString(ver))
		return 1
	})
	luaRegister(l, "waveNew", func(*lua.LState) int {
		var max uint32
		if !nilArg(l, 4) {
			max = uint32(numArg(l, 4))
		}
		w, err := loadFromSnd(strArg(l, 1), int32(numArg(l, 2)), int32(numArg(l, 3)), max)
		if err != nil {
			l.RaiseError("%v", err)
		}
		l.Push(newUserData(l, w))
		return 1
	})
	luaRegister(l, "wavePlay", func(l *lua.LState) int {
		s, ok := toUserData(l, 1).(*Sound)
		if !ok {
			userDataError(l, 1, s)
		}
		var g, n int32
		if !nilArg(l, 2) {
			g = int32(numArg(l, 2))
		}
		if !nilArg(l, 3) {
			n = int32(numArg(l, 3))
		}
		sys.soundChannels.Play(s, g, n, 100, 0.0, 0, 0, 0)
		return 0
	})
}

// Trigger redirection (equivalents of CNS/ZSS trigger redirections)
func triggerRedirection(l *lua.LState) {
	// Create a temporary dummy character to avoid possible nil checks
	sys.debugWC = newChar(0, 0)
	luaRegister(l, "enemy", func(*lua.LState) int {
		ret, n := false, int32(0)
		if !nilArg(l, 1) {
			n = int32(numArg(l, 1))
		}
		if c := sys.debugWC.enemy(n); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "enemyNear", func(*lua.LState) int {
		ret, n := false, int32(0)
		if !nilArg(l, 1) {
			n = int32(numArg(l, 1))
		}
		if c := sys.debugWC.enemyNearTrigger(n); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "helper", func(l *lua.LState) int {
		ret := false
		id, index := int32(-1), 0
		// Check if ID is provided
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		// Check if index is provided
		if !nilArg(l, 2) {
			index = int(numArg(l, 2))
		}
		if c := sys.debugWC.helperTrigger(id, index); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "helperIndex", func(*lua.LState) int {
		ret, idx := false, int32(0)
		if !nilArg(l, 1) {
			idx = int32(numArg(l, 1))
		}
		if c := sys.debugWC.helperIndexTrigger(idx); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "p2", func(*lua.LState) int {
		ret := false
		if c := sys.debugWC.p2(); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "parent", func(*lua.LState) int {
		ret := false
		if c := sys.debugWC.parent(true); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "partner", func(*lua.LState) int {
		ret, n := false, int32(0)
		if !nilArg(l, 1) {
			n = int32(numArg(l, 1))
		}
		if c := sys.debugWC.partner(n, true); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "player", func(*lua.LState) int {
		idx := int(numArg(l, 1)) - 1
		ret := false
		// Uses direct access instead of sys.getCharRoot() because debug mode shows disabled characters
		if idx >= 0 && idx < len(sys.chars) && len(sys.chars[idx]) > 0 {
			sys.debugWC, ret = sys.chars[idx][0], true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "playerId", func(*lua.LState) int {
		ret := false
		// Script version doesn't log errors because debug mode uses it
		// TODO: Script redirects should either all log errors or none of them should
		if c := sys.debugWC.playerIDTrigger(int32(numArg(l, 1)), false); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "playerIndex", func(*lua.LState) int {
		ret := false
		if c := sys.debugWC.playerIndexTrigger(int32(numArg(l, 1))); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "root", func(*lua.LState) int {
		ret := false
		if c := sys.debugWC.root(true); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "stateOwner", func(*lua.LState) int {
		ret := false
		if c := sys.debugWC.stateOwner(); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
	luaRegister(l, "target", func(l *lua.LState) int {
		ret := false
		id, index := int32(-1), 0
		// Check if ID is provided
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		// Check if index is provided
		if !nilArg(l, 2) {
			index = int(numArg(l, 2))
		}
		if c := sys.debugWC.targetTrigger(id, index); c != nil {
			sys.debugWC, ret = c, true
		}
		l.Push(lua.LBool(ret))
		return 1
	})
}

// Trigger functions (equivalents of CNS/ZSS triggers)
func triggerFunctions(l *lua.LState) {
	// abs (use math.abs)
	// acos (use math.acos)
	luaRegister(l, "aiLevel", func(*lua.LState) int {
		if !sys.debugWC.asf(ASF_noailevel) {
			l.Push(lua.LNumber(sys.debugWC.getAILevel()))
		} else {
			l.Push(lua.LNumber(0))
		}
		return 1
	})
	// aiLevelF (use aiLevel)
	luaRegister(l, "airJumpCount", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.airJumpCount))
		return 1
	})
	luaRegister(l, "alive", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.alive()))
		return 1
	})
	luaRegister(l, "alpha", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "source":
			l.Push(lua.LNumber(sys.debugWC.alpha[0]))
		case "dest":
			l.Push(lua.LNumber(sys.debugWC.alpha[1]))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "analog", func(*lua.LState) int {
		var ln lua.LNumber
		switch strings.ToLower(strArg(l, 1)) {
		case "leftx":
			ln = lua.LNumber(sys.debugWC.analogAxes[0])
		case "lefty":
			ln = lua.LNumber(sys.debugWC.analogAxes[1])
		case "rightx":
			ln = lua.LNumber(sys.debugWC.analogAxes[2])
		case "righty":
			ln = lua.LNumber(sys.debugWC.analogAxes[3])
		case "lefttrigger":
			ln = lua.LNumber(sys.debugWC.analogAxes[4])
		case "righttrigger":
			ln = lua.LNumber(sys.debugWC.analogAxes[5])
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(ln)
		return 1
	})
	luaRegister(l, "angle", func(*lua.LState) int {
		if sys.debugWC.csf(CSF_angledraw) {
			l.Push(lua.LNumber(sys.debugWC.rot.angle))
		} else {
			l.Push(lua.LNumber(0))
		}
		return 1
	})
	luaRegister(l, "anim", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.animNo))
		return 1
	})
	// animElem (use animElemTime)
	luaRegister(l, "animElemNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.animElemNo(int32(numArg(l, 1)) - 1).ToI())) // Offset by 1 because animations step before scripts run
		return 1
	})
	luaRegister(l, "animElemTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.animElemTime(int32(numArg(l, 1))).ToI()) - 1) // Offset by 1 because animations step before scripts run
		return 1
	})
	luaRegister(l, "animElemVar", func(l *lua.LState) int {
		vname := strings.ToLower(strArg(l, 1))
		var lv lua.LValue
		// Because the char's animation steps at the end of each frame, before the scripts run,
		// AnimElemVar Lua version uses curFrame instead of anim.CurrentFrame()
		f := sys.debugWC.curFrame
		if f != nil {
			switch vname {
			case "alphadest":
				lv = lua.LNumber(f.DstAlpha)
			case "alphasource":
				lv = lua.LNumber(f.SrcAlpha)
			case "angle":
				lv = lua.LNumber(f.Angle)
			case "group":
				lv = lua.LNumber(f.Group)
			case "hflip":
				lv = lua.LBool(f.Hscale < 0)
			case "image":
				lv = lua.LNumber(f.Number)
			case "numclsn1":
				lv = lua.LNumber(len(f.Clsn1))
			case "numclsn2":
				lv = lua.LNumber(len(f.Clsn2))
			case "time":
				lv = lua.LNumber(f.Time)
			case "vflip":
				lv = lua.LBool(f.Vscale < 0)
			case "xoffset":
				lv = lua.LNumber(f.Xoffset)
			case "xscale":
				lv = lua.LNumber(f.Xscale)
			case "yoffset":
				lv = lua.LNumber(f.Yoffset)
			case "yscale":
				lv = lua.LNumber(f.Yscale)
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "animExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.animExist(BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	luaRegister(l, "animLength", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.anim.totaltime))
		return 1
	})
	luaRegister(l, "animLoopCount", func(*lua.LState) int {
		if sys.debugWC.anim == nil {
			l.Push(lua.LNumber(0))
		} else {
			l.Push(lua.LNumber(sys.debugWC.anim.loopcount))
		}
		return 1
	})
	luaRegister(l, "animPlayerNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.animPN + 1))
		return 1
	})
	luaRegister(l, "animPrefix", func(*lua.LState) int {
		if sys.debugWC.animFfx == "" {
			l.Push(lua.LString("s"))
		} else {
			l.Push(lua.LString(sys.debugWC.animFfx))
		}
		return 1
	})
	luaRegister(l, "animTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.animTime()))
		return 1
	})
	// asin (use math.asin)
	// atan (use math.atan)
	// atan2 (use math.atan2)
	luaRegister(l, "attack", func(*lua.LState) int {
		l.Push(lua.LNumber(float32(sys.debugWC.gi().attackBase) * sys.debugWC.attackMul[0]))
		return 1
	})
	luaRegister(l, "attackMul", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.attackMul[0]))
		return 1
	})
	luaRegister(l, "authorName", func(*lua.LState) int {
		l.Push(lua.LString(sys.debugWC.gi().author))
		return 1
	})
	luaRegister(l, "backEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.backEdge()))
		return 1
	})
	luaRegister(l, "backEdgeBodyDist", func(*lua.LState) int {
		l.Push(lua.LNumber(int32(sys.debugWC.backEdgeBodyDist())))
		return 1
	})
	luaRegister(l, "backEdgeDist", func(*lua.LState) int {
		l.Push(lua.LNumber(int32(sys.debugWC.backEdgeDist())))
		return 1
	})
	luaRegister(l, "bgmVar", func(*lua.LState) int {
		arg := strings.ToLower(strArg(l, 1))
		// If the streamer is nil, return nil for strings
		if arg == "filename" {
			if sys.bgm.streamer == nil {
				l.Push(lua.LNil)
			} else {
				l.Push(lua.LString(sys.bgm.filename))
			}
			// Return a number
		} else {
			ln := lua.LNumber(0)
			if sys.bgm.streamer != nil {
				switch arg {
				case "freqmul":
					ln = lua.LNumber(sys.bgm.freqmul)
				case "length":
					ln = lua.LNumber(int32(sys.bgm.streamer.Len()))
				case "loop":
					ln = lua.LNumber(int32(sys.bgm.loop))
				case "loopcount":
					if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
						ln = lua.LNumber(sl.loopcount)
					}
				case "loopend":
					if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
						ln = lua.LNumber(sl.loopend)
					}
				case "loopstart":
					if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
						ln = lua.LNumber(sl.loopstart)
					}
				case "position":
					ln = lua.LNumber(int32(sys.bgm.streamer.Position()))
				case "samplerate":
					ln = lua.LNumber(float32(sys.bgm.sampleRate))
				case "startposition":
					ln = lua.LNumber(int32(sys.bgm.startPos))
				case "volume":
					ln = lua.LNumber(int32(sys.bgm.bgmVolume))
				}
			}
			l.Push(ln)
		}
		return 1
	})
	luaRegister(l, "bindID", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.bindTo.id))
		return 1
	})
	luaRegister(l, "botBoundBodyDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.botBoundBodyDist()))
		return 1
	})
	luaRegister(l, "botBoundDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.botBoundDist()))
		return 1
	})
	luaRegister(l, "bottomEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.bottomEdge()))
		return 1
	})
	luaRegister(l, "cameraPosX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.cam.Pos[0]))
		return 1
	})
	luaRegister(l, "cameraPosY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.cam.Pos[1]))
		return 1
	})
	luaRegister(l, "cameraZoom", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.cam.Scale))
		return 1
	})
	luaRegister(l, "canRecover", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.canRecover()))
		return 1
	})
	// ceil (use math.ceil)
	luaRegister(l, "clamp", func(*lua.LState) int {
		v1 := float32(numArg(l, 1))
		v2 := float32(numArg(l, 2))
		v3 := float32(numArg(l, 3))
		retv := Clamp(v1, v2, v3)
		l.Push(lua.LNumber(retv))
		return 1
	})
	luaRegister(l, "clsnOverlap", func(l *lua.LState) int {
		arg1 := strArg(l, 1)
		id := int32(numArg(l, 2))
		arg3 := strArg(l, 3)
		var c1, c2 int32
		// Get box 1 type
		switch strings.ToLower(arg1) {
		case "clsn1":
			c1 = 1
		case "clsn2":
			c1 = 2
		case "size":
			c1 = 3
		default:
			l.RaiseError("Invalid collision box type: %v", arg1)
		}
		// Get box 2 type
		switch strings.ToLower(arg3) {
		case "clsn1":
			c2 = 1
		case "clsn2":
			c2 = 2
		case "size":
			c2 = 3
		default:
			l.RaiseError("Invalid collision box type: %v", arg3)
		}
		l.Push(lua.LBool(sys.debugWC.clsnOverlapTrigger(c1, id, c2)))
		return 1
	})
	luaRegister(l, "clsnVar", func(l *lua.LState) int {
		c := strArg(l, 1)
		idx := int(numArg(l, 2))
		t := strArg(l, 3)
		v := lua.LNumber(math.NaN())
		getClsnCoord := func(offset int) {
			switch c {
			case "clsn1":
				clsn := sys.debugWC.getClsnLocal(1)
				if clsn != nil && idx >= 0 && idx < len(clsn) {
					v = lua.LNumber(clsn[idx].rect[offset])
				}
			case "clsn2":
				clsn := sys.debugWC.getClsnLocal(2)
				if clsn != nil && idx >= 0 && idx < len(clsn) {
					v = lua.LNumber(clsn[idx].rect[offset])
				}
			case "size":
				clsn := sys.debugWC.getClsnLocal(3)
				if clsn != nil && idx >= 0 && idx < len(clsn) {
					v = lua.LNumber(clsn[idx].rect[offset])
				}
			}
		}
		switch t {
		case "back":
			getClsnCoord(0)
		case "top":
			getClsnCoord(1)
		case "front":
			getClsnCoord(2)
		case "bottom":
			getClsnCoord(3)
		}
		l.Push(v)
		return 1
	})
	luaRegister(l, "comboCount", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.comboCount()))
		return 1
	})
	luaRegister(l, "command", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.commandByName(strArg(l, 1))))
		return 1
	})
	// cond (use an if statement or a and b or c)
	luaRegister(l, "consecutiveWins", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.consecutiveWins[sys.debugWC.teamside]))
		return 1
	})
	luaRegister(l, "const", func(*lua.LState) int {
		c := sys.debugWC
		var ln lua.LValue
		switch strings.ToLower(strArg(l, 1)) {
		case "data.life":
			ln = lua.LNumber(c.gi().data.life)
		case "data.power":
			ln = lua.LNumber(c.gi().data.power)
		case "data.dizzypoints":
			ln = lua.LNumber(c.gi().data.dizzypoints)
		case "data.guardpoints":
			ln = lua.LNumber(c.gi().data.guardpoints)
		case "data.attack":
			ln = lua.LNumber(c.gi().data.attack)
		case "data.defence":
			ln = lua.LNumber(c.gi().data.defence)
		case "data.fall.defence_up":
			ln = lua.LNumber(c.gi().data.fall.defence_up)
		case "data.fall.defence_mul":
			ln = lua.LNumber(1.0 / c.gi().data.fall.defence_mul)
		case "data.liedown.time":
			ln = lua.LNumber(c.gi().data.liedown.time)
		case "data.airjuggle":
			ln = lua.LNumber(c.gi().data.airjuggle)
		case "data.sparkno":
			ln = lua.LNumber(c.gi().data.sparkno)
		case "data.guard.sparkno":
			ln = lua.LNumber(c.gi().data.guard.sparkno)
		case "data.hitsound.channel":
			ln = lua.LNumber(c.gi().data.hitsound_channel)
		case "data.guardsound.channel":
			ln = lua.LNumber(c.gi().data.guardsound_channel)
		case "data.ko.echo":
			ln = lua.LNumber(c.gi().data.ko.echo)
		case "data.volume":
			ln = lua.LNumber(c.gi().data.volume)
		case "data.intpersistindex":
			ln = lua.LNumber(c.gi().data.intpersistindex)
		case "data.floatpersistindex":
			ln = lua.LNumber(c.gi().data.floatpersistindex)
		case "size.xscale":
			ln = lua.LNumber(c.size.xscale)
		case "size.yscale":
			ln = lua.LNumber(c.size.yscale)
		case "size.ground.back":
			ln = lua.LNumber(-c.size.standbox[0])
		case "size.ground.front":
			ln = lua.LNumber(c.size.standbox[2])
		case "size.air.back":
			ln = lua.LNumber(-c.size.airbox[0])
		case "size.air.front":
			ln = lua.LNumber(c.size.airbox[2])
		case "size.height":
			ln = lua.LNumber(-c.size.standbox[1])
		case "size.attack.dist", "size.attack.dist.width.front": // Optional new syntax for consistency
			ln = lua.LNumber(c.size.attack.dist.width[0])
		case "size.attack.dist.width.back":
			ln = lua.LNumber(c.size.attack.dist.width[1])
		case "size.attack.dist.height.top":
			ln = lua.LNumber(c.size.attack.dist.height[0])
		case "size.attack.dist.height.bottom":
			ln = lua.LNumber(c.size.attack.dist.height[1])
		case "size.attack.dist.depth.top":
			ln = lua.LNumber(c.size.attack.dist.depth[0])
		case "size.attack.dist.depth.bottom":
			ln = lua.LNumber(c.size.attack.dist.depth[1])
		case "size.attack.depth.top":
			ln = lua.LNumber(c.size.attack.depth[0])
		case "size.attack.depth.bottom":
			ln = lua.LNumber(c.size.attack.depth[1])
		case "size.proj.attack.dist", "size.proj.attack.dist.width.front": // Optional new syntax for consistency
			ln = lua.LNumber(c.size.proj.attack.dist.width[0])
		case "size.proj.attack.dist.width.back":
			ln = lua.LNumber(c.size.proj.attack.dist.width[1])
		case "size.proj.attack.dist.height.top":
			ln = lua.LNumber(c.size.proj.attack.dist.height[0])
		case "size.proj.attack.dist.height.bottom":
			ln = lua.LNumber(c.size.proj.attack.dist.height[1])
		case "size.proj.attack.dist.depth.top":
			ln = lua.LNumber(c.size.proj.attack.dist.depth[0])
		case "size.proj.attack.dist.depth.bottom":
			ln = lua.LNumber(c.size.proj.attack.dist.depth[1])
		case "size.proj.doscale":
			ln = lua.LNumber(c.size.proj.doscale)
		case "size.head.pos.x":
			ln = lua.LNumber(c.size.head.pos[0])
		case "size.head.pos.y":
			ln = lua.LNumber(c.size.head.pos[1])
		case "size.mid.pos.x":
			ln = lua.LNumber(c.size.mid.pos[0])
		case "size.mid.pos.y":
			ln = lua.LNumber(c.size.mid.pos[1])
		case "size.shadowoffset":
			ln = lua.LNumber(c.size.shadowoffset)
		case "size.draw.offset.x":
			ln = lua.LNumber(c.size.draw.offset[0])
		case "size.draw.offset.y":
			ln = lua.LNumber(c.size.draw.offset[1])
		case "size.depth.top":
			ln = lua.LNumber(c.size.depth[0])
		case "size.depth.bottom":
			ln = lua.LNumber(c.size.depth[1])
		case "size.weight":
			ln = lua.LNumber(c.size.weight)
		case "size.pushfactor":
			ln = lua.LNumber(c.size.pushfactor)
		case "velocity.air.gethit.airrecover.add.x":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.add[0])
		case "velocity.air.gethit.airrecover.add.y":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.add[1])
		case "velocity.air.gethit.airrecover.back":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.back)
		case "velocity.air.gethit.airrecover.down":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.down)
		case "velocity.air.gethit.airrecover.fwd":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.fwd)
		case "velocity.air.gethit.airrecover.mul.x":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.mul[0])
		case "velocity.air.gethit.airrecover.mul.y":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.mul[1])
		case "velocity.air.gethit.airrecover.up":
			ln = lua.LNumber(c.gi().velocity.air.gethit.airrecover.up)
		case "velocity.air.gethit.groundrecover.x":
			ln = lua.LNumber(c.gi().velocity.air.gethit.groundrecover[0])
		case "velocity.air.gethit.groundrecover.y":
			ln = lua.LNumber(c.gi().velocity.air.gethit.groundrecover[1])
		case "velocity.air.gethit.ko.add.x":
			ln = lua.LNumber(c.gi().velocity.air.gethit.ko.add[0])
		case "velocity.air.gethit.ko.add.y":
			ln = lua.LNumber(c.gi().velocity.air.gethit.ko.add[1])
		case "velocity.air.gethit.ko.ymin":
			ln = lua.LNumber(c.gi().velocity.air.gethit.ko.ymin)
		case "velocity.airjump.back.x":
			ln = lua.LNumber(c.gi().velocity.airjump.back)
		case "velocity.airjump.down.x":
			ln = lua.LNumber(c.gi().velocity.airjump.down[0])
		case "velocity.airjump.fwd.x":
			ln = lua.LNumber(c.gi().velocity.airjump.fwd)
		case "velocity.airjump.neu.x":
			ln = lua.LNumber(c.gi().velocity.airjump.neu[0])
		case "velocity.airjump.up.x":
			ln = lua.LNumber(c.gi().velocity.airjump.up[0])
		case "velocity.airjump.up.y":
			ln = lua.LNumber(c.gi().velocity.airjump.up[1])
		case "velocity.airjump.up.z":
			ln = lua.LNumber(c.gi().velocity.airjump.up[2])
		case "velocity.airjump.y":
			ln = lua.LNumber(c.gi().velocity.airjump.neu[1])
		case "velocity.ground.gethit.ko.add.x":
			ln = lua.LNumber(c.gi().velocity.ground.gethit.ko.add[0])
		case "velocity.ground.gethit.ko.add.y":
			ln = lua.LNumber(c.gi().velocity.ground.gethit.ko.add[1])
		case "velocity.ground.gethit.ko.xmul":
			ln = lua.LNumber(c.gi().velocity.ground.gethit.ko.xmul)
		case "velocity.ground.gethit.ko.ymin":
			ln = lua.LNumber(c.gi().velocity.ground.gethit.ko.ymin)
		case "velocity.jump.back.x":
			ln = lua.LNumber(c.gi().velocity.jump.back)
		case "velocity.jump.down.x":
			ln = lua.LNumber(c.gi().velocity.jump.down[0])
		case "velocity.jump.fwd.x":
			ln = lua.LNumber(c.gi().velocity.jump.fwd)
		case "velocity.jump.neu.x":
			ln = lua.LNumber(c.gi().velocity.jump.neu[0])
		case "velocity.jump.up.x":
			ln = lua.LNumber(c.gi().velocity.jump.up[0])
		case "velocity.jump.up.y":
			ln = lua.LNumber(c.gi().velocity.jump.up[1])
		case "velocity.jump.up.z":
			ln = lua.LNumber(c.gi().velocity.jump.up[2])
		case "velocity.jump.y":
			ln = lua.LNumber(c.gi().velocity.jump.neu[1])
		case "velocity.run.back.x":
			ln = lua.LNumber(c.gi().velocity.run.back[0])
		case "velocity.run.back.y":
			ln = lua.LNumber(c.gi().velocity.run.back[1])
		case "velocity.run.down.x":
			ln = lua.LNumber(c.gi().velocity.run.down[0])
		case "velocity.run.down.y":
			ln = lua.LNumber(c.gi().velocity.run.down[1])
		case "velocity.run.fwd.x":
			ln = lua.LNumber(c.gi().velocity.run.fwd[0])
		case "velocity.run.fwd.y":
			ln = lua.LNumber(c.gi().velocity.run.fwd[1])
		case "velocity.run.up.x":
			ln = lua.LNumber(c.gi().velocity.run.up[0])
		case "velocity.run.up.y":
			ln = lua.LNumber(c.gi().velocity.run.up[1])
		case "velocity.run.up.z":
			ln = lua.LNumber(c.gi().velocity.run.up[2])
		case "velocity.runjump.back.x":
			ln = lua.LNumber(c.gi().velocity.runjump.back[0])
		case "velocity.runjump.back.y":
			ln = lua.LNumber(c.gi().velocity.runjump.back[1])
		case "velocity.runjump.down.x":
			ln = lua.LNumber(c.gi().velocity.runjump.down[0])
		case "velocity.runjump.fwd.x":
			ln = lua.LNumber(c.gi().velocity.runjump.fwd[0])
		case "velocity.runjump.up.x":
			ln = lua.LNumber(c.gi().velocity.runjump.up[0])
		case "velocity.runjump.up.y":
			ln = lua.LNumber(c.gi().velocity.runjump.up[1])
		case "velocity.runjump.up.z":
			ln = lua.LNumber(c.gi().velocity.runjump.up[2])
		case "velocity.runjump.y":
			ln = lua.LNumber(c.gi().velocity.runjump.fwd[1])
		case "velocity.walk.back.x":
			ln = lua.LNumber(c.gi().velocity.walk.back)
		case "velocity.walk.down.x":
			ln = lua.LNumber(c.gi().velocity.walk.down[0])
		case "velocity.walk.fwd.x":
			ln = lua.LNumber(c.gi().velocity.walk.fwd)
		case "velocity.walk.up.x":
			ln = lua.LNumber(c.gi().velocity.walk.up[0])
		case "velocity.walk.up.y":
			ln = lua.LNumber(c.gi().velocity.walk.up[1])
		case "velocity.walk.up.z":
			ln = lua.LNumber(c.gi().velocity.walk.up[2])
		case "movement.airjump.num":
			ln = lua.LNumber(c.gi().movement.airjump.num)
		case "movement.airjump.height":
			ln = lua.LNumber(c.gi().movement.airjump.height)
		case "movement.yaccel":
			ln = lua.LNumber(c.gi().movement.yaccel)
		case "movement.stand.friction":
			ln = lua.LNumber(c.gi().movement.stand.friction)
		case "movement.crouch.friction":
			ln = lua.LNumber(c.gi().movement.crouch.friction)
		case "movement.stand.friction.threshold":
			ln = lua.LNumber(c.gi().movement.stand.friction_threshold)
		case "movement.crouch.friction.threshold":
			ln = lua.LNumber(c.gi().movement.crouch.friction_threshold)
		case "movement.air.gethit.groundlevel":
			ln = lua.LNumber(c.gi().movement.air.gethit.groundlevel)
		case "movement.air.gethit.groundrecover.ground.threshold":
			ln = lua.LNumber(
				c.gi().movement.air.gethit.groundrecover.ground.threshold)
		case "movement.air.gethit.groundrecover.groundlevel":
			ln = lua.LNumber(c.gi().movement.air.gethit.groundrecover.groundlevel)
		case "movement.air.gethit.airrecover.threshold":
			ln = lua.LNumber(c.gi().movement.air.gethit.airrecover.threshold)
		case "movement.air.gethit.airrecover.yaccel":
			ln = lua.LNumber(c.gi().movement.air.gethit.airrecover.yaccel)
		case "movement.air.gethit.trip.groundlevel":
			ln = lua.LNumber(c.gi().movement.air.gethit.trip.groundlevel)
		case "movement.down.bounce.offset.x":
			ln = lua.LNumber(c.gi().movement.down.bounce.offset[0])
		case "movement.down.bounce.offset.y":
			ln = lua.LNumber(c.gi().movement.down.bounce.offset[1])
		case "movement.down.bounce.yaccel":
			ln = lua.LNumber(c.gi().movement.down.bounce.yaccel)
		case "movement.down.bounce.groundlevel":
			ln = lua.LNumber(c.gi().movement.down.bounce.groundlevel)
		case "movement.down.gethit.offset.x":
			ln = lua.LNumber(c.gi().movement.down.gethit.offset[0])
		case "movement.down.gethit.offset.y":
			ln = lua.LNumber(c.gi().movement.down.gethit.offset[1])
		case "movement.down.friction.threshold":
			ln = lua.LNumber(c.gi().movement.down.friction_threshold)
		default:
			mv := c.gi().constants[strings.ToLower(strArg(l, 1))]
			if mv.Type == VT_String {
				ln = lua.LString(mv.Str)
			} else {
				ln = lua.LNumber(mv.Num)
			}
		}
		l.Push(ln)
		return 1
	})
	luaRegister(l, "const1080p", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.constp(1920, float32(numArg(l, 1))).ToF()))
		return 1
	})
	luaRegister(l, "const240p", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.constp(320, float32(numArg(l, 1))).ToF()))
		return 1
	})
	luaRegister(l, "const480p", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.constp(640, float32(numArg(l, 1))).ToF()))
		return 1
	})
	luaRegister(l, "const720p", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.constp(1280, float32(numArg(l, 1))).ToF()))
		return 1
	})
	// cos (use math.cos)
	luaRegister(l, "ctrl", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.ctrl()))
		return 1
	})
	luaRegister(l, "customBoundLeft", func(*lua.LState) int {
		left, _ := sys.debugWC.customBoundValues()
		l.Push(lua.LNumber(left))
		return 1
	})
	luaRegister(l, "customBoundRight", func(*lua.LState) int {
		_, right := sys.debugWC.customBoundValues()
		l.Push(lua.LNumber(right))
		return 1
	})
	luaRegister(l, "customBoundZTop", func(*lua.LState) int {
		top, _ := sys.debugWC.customBounds.Z.values(sys.zmin, sys.zmax)
		l.Push(lua.LNumber(top))
		return 1
	})
	luaRegister(l, "customBoundZBottom", func(*lua.LState) int {
		_, bottom := sys.debugWC.customBounds.Z.values(sys.zmin, sys.zmax)
		l.Push(lua.LNumber(bottom))
		return 1
	})
	luaRegister(l, "debugMode", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "accel":
			l.Push(lua.LNumber(sys.debugAccel))
		case "clsndisplay":
			l.Push(lua.LBool(sys.clsnDisplay))
		case "debugdisplay":
			l.Push(lua.LBool(sys.debugDisplay))
		case "lifebarhide":
			l.Push(lua.LBool(sys.lifebarHide))
		case "roundreset":
			l.Push(lua.LBool(sys.roundResetFlg))
		case "wireframedisplay":
			l.Push(lua.LBool(sys.wireframeDisplay))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "decisiveRound", func(*lua.LState) int {
		l.Push(lua.LBool(sys.decisiveRound[sys.debugWC.playerNo&1]))
		return 1
	})
	luaRegister(l, "defence", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.finalDefense * 100))
		return 1
	})
	luaRegister(l, "defenceMul", func(*lua.LState) int {
		l.Push(lua.LNumber(float32(sys.debugWC.finalDefense / float64(sys.debugWC.gi().defenceBase) * 100)))
		return 1
	})
	// deg (use math.deg)
	luaRegister(l, "dialogueVar", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "cue":
			l.Push(lua.LString(sys.motif.speech().varCue()))
		case "line":
			l.Push(lua.LNumber(sys.motif.speech().varLine()))
		case "playerid":
			l.Push(lua.LNumber(sys.motif.speech().varPlayerID()))
		case "side":
			l.Push(lua.LNumber(sys.motif.speech().varSide()))
		case "skipped":
			l.Push(lua.LBool(sys.motif.speech().varSkipped()))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "displayName", func(*lua.LState) int {
		l.Push(lua.LString(sys.debugWC.gi().displayname))
		return 1
	})
	luaRegister(l, "dizzy", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.scf(SCF_dizzy)))
		return 1
	})
	luaRegister(l, "dizzyPoints", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.dizzyPoints))
		return 1
	})
	luaRegister(l, "dizzyPointsMax", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.dizzyPointsMax))
		return 1
	})
	luaRegister(l, "drawGame", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.drawgame()))
		return 1
	})
	luaRegister(l, "drawPal", func(*lua.LState) int {
		var ln lua.LNumber
		switch strings.ToLower(strArg(l, 1)) {
		case "group":
			ln = lua.LNumber(sys.debugWC.drawPal()[0])
		case "index":
			ln = lua.LNumber(sys.debugWC.drawPal()[1])
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(ln)
		return 1
	})
	// e (use math.exp(1))
	luaRegister(l, "envShakeVar", func(*lua.LState) int {
		var ln lua.LNumber
		switch strings.ToLower(strArg(l, 1)) {
		case "time":
			ln = lua.LNumber(sys.envShake.curTime)
		case "freq":
			ln = lua.LNumber(sys.envShake.freq)
		case "phase":
			ln = lua.LNumber(sys.envShake.phase)
		case "ampl":
			ln = lua.LNumber(sys.envShake.ampl)
		case "dir":
			ln = lua.LNumber(sys.envShake.dir)
		case "diradd":
			ln = lua.LNumber(sys.envShake.diradd)
		case "decay":
			ln = lua.LNumber(sys.envShake.decay)
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(ln)
		return 1
	})
	// exp (use math.exp)
	luaRegister(l, "explodVar", func(*lua.LState) int {
		var lv lua.LValue
		id := int32(numArg(l, 1))
		idx := int(numArg(l, 2))
		vname := strArg(l, 3)
		// Get explod
		e := sys.debugWC.getSingleExplod(id, idx, true)
		// Handle returns
		if e != nil {
			switch strings.ToLower(vname) {
			case "accel x":
				lv = lua.LNumber(e.accel[0])
			case "accel y":
				lv = lua.LNumber(e.accel[1])
			case "accel z":
				lv = lua.LNumber(e.accel[2])
			case "anim":
				lv = lua.LNumber(e.animNo)
			case "angle":
				lv = lua.LNumber(e.rot.angle + e.interpolate_rot[0].angle)
			case "angle x":
				lv = lua.LNumber(e.rot.xangle + e.interpolate_rot[0].xangle)
			case "angle y":
				lv = lua.LNumber(e.rot.yangle + e.interpolate_rot[0].yangle)
			case "animelem":
				lv = lua.LNumber(e.anim.curelem + 1)
			case "animelemtime":
				lv = lua.LNumber(e.anim.curelemtime)
			case "animplayerno":
				lv = lua.LNumber(e.animPN + 1)
			case "animprefix":
				if e.anim_ffx == "" {
					lv = lua.LString("s")
				} else {
					lv = lua.LString(e.anim_ffx)
				}
			case "animtime":
				lv = lua.LNumber(e.anim.AnimTime())
			case "spriteplayerno":
				lv = lua.LNumber(e.spritePN + 1)
			case "bindid":
				lv = lua.LNumber(e.bindId)
			case "bindtime":
				lv = lua.LNumber(e.bindtime)
			case "drawpal group":
				lv = lua.LNumber(sys.debugWC.explodDrawPal(e)[0])
			case "drawpal index":
				lv = lua.LNumber(sys.debugWC.explodDrawPal(e)[1])
			case "facing":
				lv = lua.LNumber(e.trueFacing())
			case "friction x":
				lv = lua.LNumber(e.friction[0])
			case "friction y":
				lv = lua.LNumber(e.friction[1])
			case "friction z":
				lv = lua.LNumber(e.friction[2])
			case "id":
				lv = lua.LNumber(e.id)
			case "layerno":
				lv = lua.LNumber(e.layerno)
			case "pausemovetime":
				lv = lua.LNumber(e.pausemovetime)
			case "pos x":
				lv = lua.LNumber(e.pos[0] + e.offset[0] + e.relativePos[0] + e.interpolate_pos[0])
			case "pos y":
				lv = lua.LNumber(e.pos[1] + e.offset[1] + e.relativePos[1] + e.interpolate_pos[1])
			case "pos z":
				lv = lua.LNumber(e.pos[2] + e.offset[2] + e.relativePos[2] + e.interpolate_pos[2])
			case "removetime":
				lv = lua.LNumber(e.removetime)
			case "scale x":
				lv = lua.LNumber(e.scale[0] * e.interpolate_scale[0])
			case "scale y":
				lv = lua.LNumber(e.scale[1] * e.interpolate_scale[1])
			case "sprpriority":
				lv = lua.LNumber(e.sprpriority)
			case "time":
				lv = lua.LNumber(e.time)
			case "vel x":
				lv = lua.LNumber(e.velocity[0])
			case "vel y":
				lv = lua.LNumber(e.velocity[1])
			case "vel z":
				lv = lua.LNumber(e.velocity[2])
			case "xshear":
				lv = lua.LNumber(e.xshear)
			case "shader":
				lv = lua.LString(e.customShader.name)
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "facing", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.facing))
		return 1
	})
	luaRegister(l, "fightScreenState", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "fightdisplay":
			l.Push(lua.LBool(sys.fightScreen.round.fightDisplayPhase == 1))
		case "kodisplay":
			l.Push(lua.LBool(sys.fightScreen.round.koDisplayPhase == 1))
		case "rounddisplay":
			l.Push(lua.LBool(sys.fightScreen.round.roundDisplayPhase == 1))
		case "windisplay":
			l.Push(lua.LBool(sys.fightScreen.round.winDisplayPhase == 1))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "fightScreenVar", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "info.name":
			l.Push(lua.LString(sys.fightScreen.name))
		case "info.localcoord.x":
			l.Push(lua.LNumber(sys.fightScreen.localcoord[0]))
		case "info.localcoord.y":
			l.Push(lua.LNumber(sys.fightScreen.localcoord[1]))
		case "info.author":
			l.Push(lua.LString(sys.fightScreen.author))
		case "round.ctrl.time":
			l.Push(lua.LNumber(sys.fightScreen.round.ctrl_time))
		case "round.over.hittime":
			l.Push(lua.LNumber(sys.fightScreen.round.over_hittime))
		case "round.over.time":
			l.Push(lua.LNumber(sys.fightScreen.round.over_time))
		case "round.over.waittime":
			l.Push(lua.LNumber(sys.fightScreen.round.over_waittime))
		case "round.over.wintime":
			l.Push(lua.LNumber(sys.fightScreen.round.over_wintime))
		case "round.slow.time":
			l.Push(lua.LNumber(sys.fightScreen.round.slow_time))
		case "round.start.waittime":
			l.Push(lua.LNumber(sys.fightScreen.round.start_waittime))
		case "round.callfight.time":
			l.Push(lua.LNumber(sys.fightScreen.round.callfight_time))
		case "time.framespercount":
			l.Push(lua.LNumber(sys.fightScreen.time.framespercount))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "fightTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.matchTime))
		return 1
	})
	luaRegister(l, "firstAttack", func(*lua.LState) int {
		l.Push(lua.LBool(sys.firstAttack[sys.debugWC.teamside] == sys.debugWC.playerNo))
		return 1
	})
	// float (not needed, Lua numbers are floats)
	// floor (use math.floor)
	luaRegister(l, "frontEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.frontEdge()))
		return 1
	})
	luaRegister(l, "frontEdgeBodyDist", func(*lua.LState) int {
		l.Push(lua.LNumber(int32(sys.debugWC.frontEdgeBodyDist())))
		return 1
	})
	luaRegister(l, "frontEdgeDist", func(*lua.LState) int {
		l.Push(lua.LNumber(int32(sys.debugWC.frontEdgeDist())))
		return 1
	})
	luaRegister(l, "fvar", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.fvarGet(int32(numArg(l, 1))).ToF()))
		return 1
	})
	luaRegister(l, "gameHeight", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.gameHeight()))
		return 1
	})
	luaRegister(l, "gameMode", func(*lua.LState) int {
		if !nilArg(l, 1) {
			l.Push(lua.LBool(sys.gameMode == strArg(l, 1)))
		} else {
			l.Push(lua.LString(sys.gameMode))
		}
		return 1
	})
	luaRegister(l, "gameOption", func(l *lua.LState) int {
		value, err := sys.cfg.GetValue(strArg(l, 1))
		if err == nil {
			lv := toLValue(l, value)
			l.Push(lv)
			return 1
		}
		l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		return 0
	})
	luaRegister(l, "gameTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.gameTime()))
		return 1
	})
	luaRegister(l, "gameVar", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "introtime":
			if sys.intro > 0 {
				l.Push(lua.LNumber(sys.intro))
			} else {
				l.Push(lua.LNumber(0))
			}
		case "outrotime":
			if sys.intro < 0 {
				l.Push(lua.LNumber(-sys.intro))
			} else {
				l.Push(lua.LNumber(0))
			}
		case "pausetime":
			l.Push(lua.LNumber(sys.pausetime))
		case "slowtime":
			l.Push(lua.LNumber(sys.getSlowtime()))
		case "superpausetime":
			l.Push(lua.LNumber(sys.supertime))
		case "persistrounds":
			l.Push(lua.LBool(sys.sel.gameParams.PersistRounds))
		case "persistlife":
			l.Push(lua.LBool(sys.sel.gameParams.PersistLife))
		case "persistmusic":
			l.Push(lua.LBool(sys.sel.gameParams.PersistMusic))
		case "hidebars":
			l.Push(lua.LBool(sys.lifebarHide || sys.dialogueHideBars || sys.motif.di.active))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "gameWidth", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.gameWidth()))
		return 1
	})
	luaRegister(l, "getHitVar", func(*lua.LState) int {
		c := sys.debugWC
		var lv lua.LValue
		switch strings.ToLower(strArg(l, 1)) {
		case "animtype":
			lv = lua.LNumber(c.gethitAnimtype())
		case "air.animtype":
			lv = lua.LNumber(c.ghv.airanimtype)
		case "ground.animtype":
			lv = lua.LNumber(c.ghv.groundanimtype)
		case "fall.animtype":
			lv = lua.LNumber(c.ghv.fall_animtype)
		case "type":
			lv = lua.LNumber(c.ghv._type)
		case "airtype":
			lv = lua.LNumber(c.ghv.airtype)
		case "groundtype":
			lv = lua.LNumber(c.ghv.groundtype)
		case "damage":
			lv = lua.LNumber(c.ghv.damage)
		case "guardcount":
			lv = lua.LNumber(c.ghv.guardcount)
		case "hit":
			lv = lua.LBool(c.ghv.contact == MC_Hit)
		case "hitcount":
			lv = lua.LNumber(c.ghv.hitcount)
		case "fallcount":
			lv = lua.LNumber(c.ghv.fallcount)
		case "hitshaketime":
			lv = lua.LNumber(c.ghv.hitshaketime)
		case "hittime":
			lv = lua.LNumber(c.ghv.hittime)
		case "stand.friction":
			sf := c.ghv.stand_friction
			if math.IsNaN(float64(sf)) {
				sf = c.gi().movement.stand.friction
			}
			lv = lua.LNumber(sf)
		case "crouch.friction":
			cf := c.ghv.crouch_friction
			if math.IsNaN(float64(cf)) {
				cf = c.gi().movement.crouch.friction
			}
			lv = lua.LNumber(cf)
		case "slidetime":
			lv = lua.LNumber(c.ghv.slidetime)
		case "ctrltime":
			lv = lua.LNumber(c.ghv.ctrltime)
		case "recovertime", "down.recovertime": // Added second term for consistency
			lv = lua.LNumber(c.ghv.down_recovertime)
		case "xoff":
			lv = lua.LNumber(c.ghv.xoff)
		case "yoff":
			lv = lua.LNumber(c.ghv.yoff)
		case "zoff":
			lv = lua.LNumber(c.ghv.zoff)
		case "xvel":
			lv = lua.LNumber(c.ghv.xvel)
		case "yvel":
			lv = lua.LNumber(c.ghv.yvel)
		case "zvel":
			lv = lua.LNumber(c.ghv.zvel)
		case "xaccel":
			lv = lua.LNumber(c.ghv.xaccel)
		case "yaccel":
			lv = lua.LNumber(c.ghv.yaccel)
		case "zaccel":
			lv = lua.LNumber(c.ghv.zaccel)
		case "xveladd":
			lv = lua.LNumber(c.ghv.xveladd)
		case "yveladd":
			lv = lua.LNumber(c.ghv.yveladd)
		case "hitid", "chainid":
			lv = lua.LNumber(c.ghv.chainId())
		case "guarded":
			lv = lua.LBool(c.ghv.contact == MC_Guarded)
		case "isbound":
			lv = lua.LBool(c.targetBinder() != nil)
		case "fall":
			lv = lua.LBool(c.ghv.fallflag)
		case "fall.damage":
			lv = lua.LNumber(c.ghv.fall_damage)
		case "fall.xvel":
			if math.IsNaN(float64(c.ghv.fall_xvelocity)) {
				lv = lua.LNumber(-32760) // Winmugen behavior
			} else {
				lv = lua.LNumber(c.ghv.fall_xvelocity)
			}
		case "fall.yvel":
			lv = lua.LNumber(c.ghv.fall_yvelocity)
		case "fall.zvel":
			if math.IsNaN(float64(c.ghv.fall_zvelocity)) {
				lv = lua.LNumber(-32760) // Winmugen behavior
			} else {
				lv = lua.LNumber(c.ghv.fall_zvelocity)
			}
		case "fall.recover":
			lv = lua.LBool(c.ghv.fall_recover)
		case "fall.time":
			lv = lua.LNumber(c.ghv.fall_time)
		case "fall.recovertime":
			lv = lua.LNumber(c.ghv.fall_recovertime)
		case "fall.kill":
			lv = lua.LBool(c.ghv.fall_kill)
		case "fall.envshake.time":
			lv = lua.LNumber(c.ghv.fall_envshake_time)
		case "fall.envshake.freq":
			lv = lua.LNumber(c.ghv.fall_envshake_freq)
		case "fall.envshake.phase":
			lv = lua.LNumber(c.ghv.fall_envshake_phase)
		case "fall.envshake.ampl":
			lv = lua.LNumber(c.ghv.fall_envshake_ampl)
		case "fall.envshake.mul":
			lv = lua.LNumber(c.ghv.fall_envshake_mul)
		case "fall.envshake.dir":
			lv = lua.LNumber(c.ghv.fall_envshake_dir)
		case "fall.envshake.diradd":
			lv = lua.LNumber(c.ghv.fall_envshake_diradd)
		case "fall.envshake.decay":
			lv = lua.LNumber(c.ghv.fall_envshake_decay)
		case "attr":
			lv = lua.LString(attrString(c.ghv.attr))
		case "dizzypoints":
			lv = lua.LNumber(c.ghv.dizzypoints)
		case "guardpoints":
			lv = lua.LNumber(c.ghv.guardpoints)
		case "playerid":
			lv = lua.LNumber(c.ghv.playerid)
		case "playerno":
			lv = lua.LNumber(c.ghv.playerno + 1)
		case "teamside":
			lv = lua.LNumber(c.ghv.teamside + 1)
		case "redlife":
			lv = lua.LNumber(c.ghv.redlife)
		case "reversed":
			lv = lua.LBool(c.ghv.contact == MC_Reversed)
		case "score":
			lv = lua.LNumber(c.ghv.score)
		case "hitdamage":
			lv = lua.LNumber(c.ghv.hitdamage)
		case "guarddamage":
			lv = lua.LNumber(c.ghv.guarddamage)
		case "power":
			lv = lua.LNumber(c.ghv.power)
		case "hitpower":
			lv = lua.LNumber(c.ghv.hitpower)
		case "guardpower":
			lv = lua.LNumber(c.ghv.guardpower)
		case "kill":
			lv = lua.LBool(c.ghv.kill)
		case "priority":
			lv = lua.LNumber(c.ghv.priority)
		case "facing":
			lv = lua.LNumber(c.ghv.facing)
		case "ground.velocity.x":
			lv = lua.LNumber(c.ghv.ground_velocity[0])
		case "ground.velocity.y":
			lv = lua.LNumber(c.ghv.ground_velocity[1])
		case "ground.velocity.z":
			lv = lua.LNumber(c.ghv.ground_velocity[2])
		case "air.velocity.x":
			lv = lua.LNumber(c.ghv.air_velocity[0])
		case "air.velocity.y":
			lv = lua.LNumber(c.ghv.air_velocity[1])
		case "air.velocity.z":
			lv = lua.LNumber(c.ghv.air_velocity[2])
		case "down.velocity.x":
			lv = lua.LNumber(c.ghv.down_velocity[0])
		case "down.velocity.y":
			lv = lua.LNumber(c.ghv.down_velocity[1])
		case "down.velocity.z":
			lv = lua.LNumber(c.ghv.down_velocity[2])
		case "guard.velocity.x":
			lv = lua.LNumber(c.ghv.guard_velocity[0])
		case "guard.velocity.y":
			lv = lua.LNumber(c.ghv.guard_velocity[1])
		case "guard.velocity.z":
			lv = lua.LNumber(c.ghv.guard_velocity[2])
		case "airguard.velocity.x":
			lv = lua.LNumber(c.ghv.airguard_velocity[0])
		case "airguard.velocity.y":
			lv = lua.LNumber(c.ghv.airguard_velocity[1])
		case "airguard.velocity.z":
			lv = lua.LNumber(c.ghv.airguard_velocity[2])
		case "frame":
			lv = lua.LBool(c.ghv.frame)
		case "down.recover":
			lv = lua.LBool(c.ghv.down_recover)
		case "guardflag":
			lv = lua.LString(flagString(c.ghv.guardflag))
		case "keepstate":
			lv = lua.LBool(c.ghv.keepstate)
		case "projid":
			lv = lua.LNumber(c.ghv.projid)
		case "guardko":
			lv = lua.LBool(c.ghv.guardko)
		case "sparkx":
			lv = lua.LNumber(c.ghv.sparkxy[0])
		case "sparky":
			lv = lua.LNumber(c.ghv.sparkxy[1])
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "groundAngle", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.groundAngle))
		return 1
	})
	luaRegister(l, "groundLevel", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.groundLevel))
		return 1
	})
	luaRegister(l, "guardBreak", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.scf(SCF_guardbreak)))
		return 1
	})
	luaRegister(l, "guardCount", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.guardCount))
		return 1
	})
	luaRegister(l, "guardPoints", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.guardPoints))
		return 1
	})
	luaRegister(l, "guardPointsMax", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.guardPointsMax))
		return 1
	})
	luaRegister(l, "helperIndexExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.helperIndexExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	// helperName (use name after redirecting with helper)
	luaRegister(l, "helperVar", func(l *lua.LState) int {
		vname := strArg(l, 1)
		var lv lua.LValue
		c := sys.debugWC
		if c.helperIndex > 0 {
			switch strings.ToLower(vname) {
			case "clsnproxy":
				lv = lua.LBool(c.isclsnproxy)
			case "helpertype":
				lv = lua.LNumber(c.helperType)
			case "id":
				lv = lua.LNumber(c.helperId)
			case "keyctrl":
				lv = lua.LBool(c.keyctrl[0])
			case "ownclsnscale":
				lv = lua.LBool(c.ownclsnscale)
			case "ownpal":
				lv = lua.LBool(c.ownpal)
			case "ownprojectile":
				lv = lua.LBool(c.ownProjectile)
			case "preserve":
				lv = lua.LBool(c.preserve)
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "hitByAttr", func(*lua.LState) int {
		flg := int32(0)
		input := strings.ToLower(strArg(l, 1))
		// Split input at the commas
		attr := strings.Split(input, ",")
		if len(attr) < 2 {
			l.RaiseError("Attribute must contain at least two flags separated by ','")
			return 0
		}
		// Get SCA attribute
		attrsca := strings.TrimSpace(attr[0])
		for _, letter := range attrsca {
			switch letter {
			case 's':
				flg |= int32(ST_S)
			case 'c':
				flg |= int32(ST_C)
			case 'a':
				flg |= int32(ST_A)
			default:
				l.RaiseError("Invalid attribute: %c", letter)
				return 0
			}
		}
		// Get attack type attributes
		for i := 1; i < len(attr); i++ {
			attrtype := strings.TrimSpace(attr[i])
			switch attrtype {
			case "na":
				flg |= int32(AT_NA)
			case "nt":
				flg |= int32(AT_NT)
			case "np":
				flg |= int32(AT_NP)
			case "sa":
				flg |= int32(AT_SA)
			case "st":
				flg |= int32(AT_ST)
			case "sp":
				flg |= int32(AT_SP)
			case "ha":
				flg |= int32(AT_HA)
			case "ht":
				flg |= int32(AT_HT)
			case "hp":
				flg |= int32(AT_HP)
			case "aa":
				flg |= int32(AT_AA)
			case "at":
				flg |= int32(AT_AT)
			case "ap":
				flg |= int32(AT_AP)
			case "n":
				flg |= int32(AT_NA | AT_NT | AT_NP)
			case "s":
				flg |= int32(AT_SA | AT_ST | AT_SP)
			case "h", "a":
				flg |= int32(AT_HA | AT_HT | AT_HP)
			default:
				l.RaiseError("Invalid attribute: %s", attrtype)
				return 0
			}
		}
		l.Push(lua.LBool(sys.debugWC.hitByAttrTrigger(flg)))
		return 1
	})
	luaRegister(l, "hitCount", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.hitCount))
		return 1
	})
	luaRegister(l, "hitDefAttr", func(*lua.LState) int {
		l.Push(lua.LString(attrString(sys.debugWC.hitdef.attr)))
		return 1
	})
	luaRegister(l, "hitDefVar", func(*lua.LState) int {
		c := sys.debugWC
		switch strings.ToLower(strArg(l, 1)) {
		case "guard.dist.width.back":
			l.Push(lua.LNumber(c.hitdef.guard_dist_x[1]))
		case "guard.dist.width.front":
			l.Push(lua.LNumber(c.hitdef.guard_dist_x[0]))
		case "guard.dist.height.bottom":
			l.Push(lua.LNumber(c.hitdef.guard_dist_y[1]))
		case "guard.dist.height.top":
			l.Push(lua.LNumber(c.hitdef.guard_dist_y[0]))
		case "guard.dist.depth.bottom":
			l.Push(lua.LNumber(c.hitdef.guard_dist_z[1]))
		case "guard.dist.depth.top":
			l.Push(lua.LNumber(c.hitdef.guard_dist_z[0]))
		case "guard.pausetime":
			l.Push(lua.LNumber(c.hitdef.guard_pausetime[0]))
		case "guard.shaketime":
			l.Push(lua.LNumber(c.hitdef.guard_pausetime[1]))
		case "guard.sparkno":
			l.Push(lua.LNumber(c.hitdef.guard_sparkno))
		case "guarddamage":
			l.Push(lua.LNumber(c.hitdef.guarddamage))
		case "guardflag":
			l.Push(lua.LString(flagString(c.hitdef.guardflag)))
		case "guardsound.group":
			l.Push(lua.LNumber(c.hitdef.guardsound[0]))
		case "guardsound.number":
			l.Push(lua.LNumber(c.hitdef.guardsound[1]))
		case "hitdamage":
			l.Push(lua.LNumber(c.hitdef.hitdamage))
		case "hitflag":
			l.Push(lua.LString(flagString(c.hitdef.hitflag)))
		case "hitsound.group":
			l.Push(lua.LNumber(c.hitdef.hitsound[0]))
		case "hitsound.number":
			l.Push(lua.LNumber(c.hitdef.hitsound[1]))
		case "id":
			l.Push(lua.LNumber(c.hitdef.id))
		case "p1stateno":
			l.Push(lua.LNumber(c.hitdef.p1stateno))
		case "p2stateno":
			l.Push(lua.LNumber(c.hitdef.p2stateno))
		case "pausetime":
			l.Push(lua.LNumber(c.hitdef.pausetime[0]))
		case "priority":
			l.Push(lua.LNumber(c.hitdef.priority))
		case "shaketime":
			l.Push(lua.LNumber(c.hitdef.pausetime[1]))
		case "sparkno":
			l.Push(lua.LNumber(c.hitdef.sparkno))
		case "sparkx":
			l.Push(lua.LNumber(c.hitdef.sparkxy[0]))
		case "sparky":
			l.Push(lua.LNumber(c.hitdef.sparkxy[1]))
		case "xaccel":
			l.Push(lua.LNumber(c.hitdef.xaccel))
		case "yaccel":
			l.Push(lua.LNumber(c.hitdef.yaccel))
		case "zaccel":
			l.Push(lua.LNumber(c.hitdef.zaccel))
		case "ground.velocity.x":
			l.Push(lua.LNumber(c.hitdef.ground_velocity[0]))
		case "ground.velocity.y":
			l.Push(lua.LNumber(c.hitdef.ground_velocity[1]))
		case "ground.velocity.z":
			l.Push(lua.LNumber(c.hitdef.ground_velocity[2]))
		case "air.velocity.x":
			l.Push(lua.LNumber(c.hitdef.air_velocity[0]))
		case "air.velocity.y":
			l.Push(lua.LNumber(c.hitdef.air_velocity[1]))
		case "air.velocity.z":
			l.Push(lua.LNumber(c.hitdef.air_velocity[2]))
		case "down.velocity.x":
			l.Push(lua.LNumber(c.hitdef.down_velocity[0]))
		case "down.velocity.y":
			l.Push(lua.LNumber(c.hitdef.down_velocity[1]))
		case "down.velocity.z":
			l.Push(lua.LNumber(c.hitdef.down_velocity[2]))
		case "guard.velocity.x":
			l.Push(lua.LNumber(c.hitdef.guard_velocity[0]))
		case "guard.velocity.y":
			l.Push(lua.LNumber(c.hitdef.guard_velocity[1]))
		case "guard.velocity.z":
			l.Push(lua.LNumber(c.hitdef.guard_velocity[2]))
		case "airguard.velocity.x":
			l.Push(lua.LNumber(c.hitdef.airguard_velocity[0]))
		case "airguard.velocity.y":
			l.Push(lua.LNumber(c.hitdef.airguard_velocity[1]))
		case "airguard.velocity.z":
			l.Push(lua.LNumber(c.hitdef.airguard_velocity[2]))
		case "ground.cornerpush.veloff":
			l.Push(lua.LNumber(c.hitdef.ground_cornerpush_veloff))
		case "air.cornerpush.veloff":
			l.Push(lua.LNumber(c.hitdef.air_cornerpush_veloff))
		case "down.cornerpush.veloff":
			l.Push(lua.LNumber(c.hitdef.down_cornerpush_veloff))
		case "guard.cornerpush.veloff":
			l.Push(lua.LNumber(c.hitdef.guard_cornerpush_veloff))
		case "airguard.cornerpush.veloff":
			l.Push(lua.LNumber(c.hitdef.airguard_cornerpush_veloff))
		case "fall.xvelocity":
			l.Push(lua.LNumber(c.hitdef.fall_xvelocity))
		case "fall.yvelocity":
			l.Push(lua.LNumber(c.hitdef.fall_yvelocity))
		case "fall.zvelocity":
			l.Push(lua.LNumber(c.hitdef.fall_zvelocity))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "hitFall", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.ghv.fallflag))
		return 1
	})
	luaRegister(l, "hitOver", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.hitOver()))
		return 1
	})
	luaRegister(l, "hitOverridden", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.hoverIdx >= 0))
		return 1
	})
	luaRegister(l, "hitPauseTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.hitPauseTime))
		return 1
	})
	luaRegister(l, "hitShakeOver", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.hitShakeOver()))
		return 1
	})
	luaRegister(l, "hitVelX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ghv.xvel * sys.debugWC.facing))
		return 1
	})
	luaRegister(l, "hitVelY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ghv.yvel))
		return 1
	})
	luaRegister(l, "hitVelZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ghv.zvel))
		return 1
	})
	luaRegister(l, "id", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.id))
		return 1
	})
	// ifElse (use an if statement or a and b or c)
	luaRegister(l, "ikemenVersion", func(*lua.LState) int {
		version := sys.debugWC.gi().ikemenver
		switch strings.ToLower(strArg(l, 1)) {
		case "major":
			l.Push(lua.LNumber(version[0]))
		case "minor":
			l.Push(lua.LNumber(version[1]))
		case "patch":
			l.Push(lua.LNumber(version[2]))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "inCustomAnim", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.animPN != sys.debugWC.playerNo))
		return 1
	})
	luaRegister(l, "inCustomState", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.ss.sb.playerNo != sys.debugWC.playerNo))
		return 1
	})
	luaRegister(l, "index", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.indexTrigger()))
		return 1
	})
	luaRegister(l, "inGuardDist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.inguarddist))
		return 1
	})
	luaRegister(l, "inputTime", func(l *lua.LState) int {
		key := strArg(l, 1)
		var ln lua.LNumber
		// Check if keyctrl and cmd are valid
		if sys.debugWC.keyctrl[0] && sys.debugWC.cmd != nil {
			switch key {
			case "B":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Bb)
			case "D":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Db)
			case "F":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Fb)
			case "U":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Ub)
			case "L":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Lb)
			case "R":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.Rb)
			case "a":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.ab)
			case "b":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.bb)
			case "c":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.cb)
			case "x":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.xb)
			case "y":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.yb)
			case "z":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.zb)
			case "s":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.sb)
			case "d":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.db)
			case "w":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.wb)
			case "m":
				ln = lua.LNumber(sys.debugWC.cmd[0].Buffer.mb)
			default:
				l.RaiseError("\nInvalid argument: %v\n", key)
				return 1
			}
		}
		l.Push(lua.LNumber(ln))
		return 1
	})
	luaRegister(l, "inRunState", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.inRunState))
		return 1
	})
	// int (use math.floor, math.ceil or tonumber)
	luaRegister(l, "introState", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.introState()))
		return 1
	})
	luaRegister(l, "isAsserted", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		// AssertSpecialFlag (Mugen)
		case "invisible":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_invisible)))
		case "noairguard":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noairguard)))
		case "noautoturn":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noautoturn)))
		case "nocrouchguard":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nocrouchguard)))
		case "nojugglecheck":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nojugglecheck)))
		case "noko":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noko)))
		case "noshadow":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noshadow)))
		case "nostandguard":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nostandguard)))
		case "nowalk":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nowalk)))
		case "unguardable":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_unguardable)))
		// AssertSpecialFlag (Ikemen)
		case "animatehitpause":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_animatehitpause)))
		case "animfreeze":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_animfreeze)))
		case "autoguard":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_autoguard)))
		case "drawunder":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_drawunder)))
		case "noaibuttonjam":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noaibuttonjam)))
		case "noaicheat":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noaicheat)))
		case "noailevel":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noailevel)))
		case "noairjump":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noairjump)))
		case "nobrake":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nobrake)))
		case "nocombodisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nocombodisplay)))
		case "nocornerpush":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nocornerpush)))
		case "nocrouch":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nocrouch)))
		case "nodizzypointsdamage":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nodizzypointsdamage)))
		case "nofacep2":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofacep2)))
		case "nofallcount":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofallcount)))
		case "nofalldefenceup":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofalldefenceup)))
		case "nofallhitflag":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofallhitflag)))
		case "nofastrecoverfromliedown":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofastrecoverfromliedown)))
		case "nogetupfromliedown":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nogetupfromliedown)))
		case "noguarddamage":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noguarddamage)))
		case "noguardko":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noguardko)))
		case "noguardpointsdamage":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noguardpointsdamage)))
		case "nohardcodedkeys":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nohardcodedkeys)))
		case "nohitdamage":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nohitdamage)))
		case "noinput":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noinput)))
		case "nointroreset":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nointroreset)))
		case "nojump":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nojump)))
		case "nokofall":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nokofall)))
		case "nokovelocity":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nokovelocity)))
		case "nomakedust":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nomakedust)))
		case "nolifebaraction":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nolifebaraction)))
		case "nolifebardisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nolifebardisplay)))
		case "nopowerbardisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nopowerbardisplay)))
		case "noguardbardisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noguardbardisplay)))
		case "nostunbardisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nostunbardisplay)))
		case "nofacedisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nofacedisplay)))
		case "nonamedisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nonamedisplay)))
		case "nowinicondisplay":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nowinicondisplay)))
		case "noredlifedamage":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noredlifedamage)))
		case "noscore":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noscore)))
		case "nostand":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nostand)))
		case "noturntarget":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_noturntarget)))
		case "postroundinput":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_postroundinput)))
		case "projtypecollision":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_projtypecollision)))
		case "runfirst":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_runfirst)))
		case "runlast":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_runlast)))
		case "sizepushonly":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_sizepushonly)))
		case "nodestroyself":
			l.Push(lua.LBool(sys.debugWC.asf(ASF_nodestroyself)))
		// GlobalSpecialFlag (Mugen)
		case "globalnoko":
			l.Push(lua.LBool(sys.gsf(GSF_globalnoko)))
		case "globalnoshadow":
			l.Push(lua.LBool(sys.gsf(GSF_globalnoshadow)))
		case "intro":
			l.Push(lua.LBool(sys.gsf(GSF_intro)))
		case "nobardisplay":
			l.Push(lua.LBool(sys.gsf(GSF_nobardisplay)))
		case "nobg":
			l.Push(lua.LBool(sys.gsf(GSF_nobg)))
		case "nofg":
			l.Push(lua.LBool(sys.gsf(GSF_nofg)))
		case "nokoslow":
			l.Push(lua.LBool(sys.gsf(GSF_nokoslow)))
		case "nokosnd":
			l.Push(lua.LBool(sys.gsf(GSF_nokosnd)))
		case "nomusic":
			l.Push(lua.LBool(sys.gsf(GSF_nomusic)))
		case "roundnotover":
			l.Push(lua.LBool(sys.gsf(GSF_roundnotover)))
		case "timerfreeze":
			l.Push(lua.LBool(sys.gsf(GSF_timerfreeze)))
		// GlobalSpecialFlag (Ikemen)
		case "camerafreeze":
			l.Push(lua.LBool(sys.gsf(GSF_camerafreeze)))
		case "notimedisplay":
			l.Push(lua.LBool(sys.gsf(GSF_notimedisplay)))
		case "roundfreeze":
			l.Push(lua.LBool(sys.gsf(GSF_roundfreeze)))
		case "roundnotskip":
			l.Push(lua.LBool(sys.gsf(GSF_roundnotskip)))
		case "skipfightdisplay":
			l.Push(lua.LBool(sys.gsf(GSF_skipfightdisplay)))
		case "skipkodisplay":
			l.Push(lua.LBool(sys.gsf(GSF_skipkodisplay)))
		case "skiprounddisplay":
			l.Push(lua.LBool(sys.gsf(GSF_skiprounddisplay)))
		case "skipwindisplay":
			l.Push(lua.LBool(sys.gsf(GSF_skipwindisplay)))
		// SystemCharFlag
		case "disabled":
			l.Push(lua.LBool(sys.debugWC.scf(SCF_disabled)))
		case "over":
			l.Push(lua.LBool(sys.debugWC.scf(SCF_over_alive) || sys.debugWC.scf(SCF_over_ko)))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "isHelper", func(l *lua.LState) int {
		id, index := int32(-1), -1
		// Check if ID is provided
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		// Check if index is provided
		if !nilArg(l, 2) {
			index = int(numArg(l, 2))
		}
		l.Push(lua.LBool(sys.debugWC.isHelper(id, index)))
		return 1
	})
	luaRegister(l, "isHomeTeam", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.teamside == sys.home))
		return 1
	})
	luaRegister(l, "isHost", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.isHost()))
		return 1
	})
	luaRegister(l, "jugglePoints", func(*lua.LState) int {
		id := int32(-1)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.jugglePoints(id)))
		return 1
	})
	luaRegister(l, "lastPlayerId", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.lastCharId))
		return 1
	})
	luaRegister(l, "layerNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.layerNo))
		return 1
	})
	luaRegister(l, "leftEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.leftEdge()))
		return 1
	})
	luaRegister(l, "lerp", func(*lua.LState) int {
		a := float32(numArg(l, 1))
		b := float32(numArg(l, 2))
		amount := float32(numArg(l, 3))
		retv := a + (b-a)*Clamp(amount, 0, 1)
		l.Push(lua.LNumber(retv))
		return 1
	})
	luaRegister(l, "life", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.life))
		return 1
	})
	luaRegister(l, "lifeMax", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.lifeMax))
		return 1
	})
	// ln (use math.log)
	luaRegister(l, "localCoordX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.cgi[sys.debugWC.playerNo].localcoord[0]))
		return 1
	})
	luaRegister(l, "localCoordY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.cgi[sys.debugWC.playerNo].localcoord[1]))
		return 1
	})
	// log (use math.log(x) / math.log(base))
	luaRegister(l, "lose", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.lose()))
		return 1
	})
	luaRegister(l, "loseKO", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.loseKO()))
		return 1
	})
	luaRegister(l, "loseTime", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.loseTime()))
		return 1
	})
	luaRegister(l, "map", func(*lua.LState) int {
		name := strings.ToLower(strArg(l, 1))
		if !nilArg(l, 2) {
			name = sys.debugWC.mapIndexedKey(name, int32(numArg(l, 2)))
		}
		mv := sys.debugWC.mapArray[name]
		if mv.Type == VT_String {
			l.Push(lua.LString(mv.Str))
		} else {
			l.Push(lua.LNumber(mv.Num))
		}
		return 1
	})
	luaRegister(l, "matchNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.matchNo))
		return 1
	})
	luaRegister(l, "matchOver", func(*lua.LState) int {
		l.Push(lua.LBool(sys.matchOver()))
		return 1
	})
	// max (use math.max)
	luaRegister(l, "memberNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.memberNo + 1))
		return 1
	})
	// min (use math.min)
	luaRegister(l, "motifState", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "challenger":
			l.Push(lua.LBool(sys.motif.ch.active))
		case "continuescreen":
			l.Push(lua.LBool(sys.motif.co.active))
		case "continueyes":
			l.Push(lua.LBool(sys.motif.co.active && sys.motif.co.selected && sys.continueFlg))
		case "continueno":
			l.Push(lua.LBool(sys.motif.co.active && sys.motif.co.selected && !sys.continueFlg))
		case "demo":
			l.Push(lua.LBool(sys.motif.de.active))
		case "dialogue":
			l.Push(lua.LBool(sys.motif.di.active))
		case "menu":
			l.Push(lua.LBool(sys.motif.me.active))
		case "victoryscreen":
			l.Push(lua.LBool(sys.motif.vi.active))
		case "winscreen":
			l.Push(lua.LBool(sys.motif.wi.active))
		case "hiscore":
			l.Push(lua.LBool(sys.motif.hi.active))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	luaRegister(l, "motifVar", func(l *lua.LState) int {
		value, err := sys.motif.GetValue(strArg(l, 1))
		if err == nil {
			lv := toLValue(l, value)
			l.Push(lv)
			return 1
		}
		l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		return 0
	})
	luaRegister(l, "moveContact", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.moveContact()))
		return 1
	})
	luaRegister(l, "moveCountered", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.moveCountered()))
		return 1
	})
	luaRegister(l, "moveGuarded", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.moveGuarded()))
		return 1
	})
	luaRegister(l, "moveHit", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.moveHit()))
		return 1
	})
	luaRegister(l, "moveHitVar", func(*lua.LState) int {
		c := sys.debugWC
		var lv lua.LValue
		switch strings.ToLower(strArg(l, 1)) {
		case "cornerpush.velmul":
			lv = lua.LNumber(c.mhv.cornerpush_velmul)
		case "cornerpush.veloff":
			lv = lua.LNumber(c.mhv.cornerpush_veloff)
		case "frame":
			lv = lua.LBool(c.mhv.frame)
		case "overridden":
			lv = lua.LBool(c.mhv.overridden)
		case "playerid":
			lv = lua.LNumber(c.mhv.playerid)
		case "playerno":
			lv = lua.LNumber(c.mhv.playerno + 1)
		case "power":
			lv = lua.LNumber(c.mhv.power)
		case "sparkx":
			lv = lua.LNumber(c.mhv.sparkxy[0])
		case "sparky":
			lv = lua.LNumber(c.mhv.sparkxy[1])
		case "uniqhit":
			lv = lua.LNumber(len(c.hitdefTargets))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "moveReversed", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.moveReversed()))
		return 1
	})
	luaRegister(l, "moveType", func(*lua.LState) int {
		s := sys.debugWC.ss.moveType.TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "mugenVersion", func(*lua.LState) int {
		version := sys.debugWC.gi().mugenver
		switch strings.ToLower(strArg(l, 1)) {
		case "major":
			l.Push(lua.LNumber(version[0]))
		case "minor":
			l.Push(lua.LNumber(version[1]))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		return 1
	})
	// name also returns p1Name-p8Name variants and helperName
	luaRegister(l, "name", func(*lua.LState) int {
		n := int32(1)
		if !nilArg(l, 1) {
			n = int32(numArg(l, 1))
		}
		if n <= 2 {
			l.Push(lua.LString(sys.debugWC.name))
		} else if ^n&1+1 == 1 {
			if p := sys.debugWC.partner(n/2-1, false); p != nil {
				l.Push(lua.LString(p.name))
			} else {
				l.Push(lua.LString(""))
			}
		} else {
			if p := sys.charList.enemyNear(sys.debugWC, n/2-1, true); p != nil {
				l.Push(lua.LString(p.name))
			} else {
				l.Push(lua.LString(""))
			}
		}
		return 1
	})
	luaRegister(l, "numEnemy", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.numEnemy()))
		return 1
	})
	luaRegister(l, "numExplod", func(*lua.LState) int {
		id := int32(-1)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.numExplod(BytecodeInt(id)).ToI()))
		return 1
	})
	luaRegister(l, "numHelper", func(*lua.LState) int {
		id := int32(0)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.numHelper(BytecodeInt(id)).ToI()))
		return 1
	})
	luaRegister(l, "numPartner", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.numPartner()))
		return 1
	})
	luaRegister(l, "numPlayer", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.numPlayer()))
		return 1
	})
	luaRegister(l, "numProj", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.numProj()))
		return 1
	})
	luaRegister(l, "numProjId", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.numProjID(
			BytecodeInt(int32(numArg(l, 1)))).ToI()))
		return 1
	})
	luaRegister(l, "numStageBg", func(*lua.LState) int {
		id := int32(-1)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.numStageBG(BytecodeInt(id)).ToI()))
		return 1
	})
	luaRegister(l, "numTarget", func(*lua.LState) int {
		id := int32(-1)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.numTarget(BytecodeInt(id)).ToI()))
		return 1
	})
	luaRegister(l, "numText", func(*lua.LState) int {
		id := int32(-1)
		if !nilArg(l, 1) {
			id = int32(numArg(l, 1))
		}
		l.Push(lua.LNumber(sys.debugWC.numText(BytecodeInt(id)).ToI()))
		return 1
	})
	luaRegister(l, "offsetX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.offset[0]))
		return 1
	})
	luaRegister(l, "offsetY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.offset[1]))
		return 1
	})
	luaRegister(l, "outroState", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.outroState()))
		return 1
	})
	// p1Name, p2Name, p3Name, p4Name, p5Name, p6Name, p7Name, p8Name (use name(n))
	luaRegister(l, "p2BodyDistX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.p2BodyDistX(sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2BodyDistY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.p2BodyDistY(sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2BodyDistZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.p2BodyDistZ(sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2DistX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistX(sys.debugWC.p2(), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2DistY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistY(sys.debugWC.p2(), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2DistZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistZ(sys.debugWC.p2(), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "p2Life", func(*lua.LState) int {
		if p2 := sys.debugWC.p2(); p2 != nil {
			l.Push(lua.LNumber(p2.life))
		} else {
			l.Push(lua.LNumber(-1))
		}
		return 1
	})
	luaRegister(l, "p2MoveType", func(*lua.LState) int {
		if p2 := sys.debugWC.p2(); p2 != nil {
			s := p2.ss.moveType.TriggerValue()
			l.Push(lua.LString(s))
		} else {
			l.Push(lua.LString(""))
		}
		return 1
	})
	luaRegister(l, "p2StateNo", func(*lua.LState) int {
		if p2 := sys.debugWC.p2(); p2 != nil {
			l.Push(lua.LNumber(p2.ss.no))
		} else {
			l.Push(lua.LNumber(-1))
		}
		return 1
	})
	luaRegister(l, "p2StateType", func(*lua.LState) int {
		if p2 := sys.debugWC.p2(); p2 != nil {
			s := p2.ss.stateType.TriggerValue()
			l.Push(lua.LString(s))
		} else {
			l.Push(lua.LString(""))
		}
		return 1
	})
	luaRegister(l, "palFxVar", func(*lua.LState) int {
		var ln lua.LNumber
		switch strings.ToLower(strArg(l, 1)) {
		case "time":
			ln = lua.LNumber(sys.debugWC.palfxvar(0))
		case "add.r":
			ln = lua.LNumber(sys.debugWC.palfxvar(1))
		case "add.g":
			ln = lua.LNumber(sys.debugWC.palfxvar(2))
		case "add.b":
			ln = lua.LNumber(sys.debugWC.palfxvar(3))
		case "mul.r":
			ln = lua.LNumber(sys.debugWC.palfxvar(4))
		case "mul.g":
			ln = lua.LNumber(sys.debugWC.palfxvar(5))
		case "mul.b":
			ln = lua.LNumber(sys.debugWC.palfxvar(6))
		case "color":
			ln = lua.LNumber(sys.debugWC.palfxvar2(1))
		case "hue":
			ln = lua.LNumber(sys.debugWC.palfxvar2(2))
		case "scroll":
			ln = lua.LNumber(sys.debugWC.palfxvar2(3))
		case "invertall":
			ln = lua.LNumber(sys.debugWC.palfxvar(-1))
		case "invertblend":
			ln = lua.LNumber(sys.debugWC.palfxvar(-2))
		case "bg.time":
			ln = lua.LNumber(sys.palfxvar(0, 1))
		case "bg.add.r":
			ln = lua.LNumber(sys.palfxvar(1, 1))
		case "bg.add.g":
			ln = lua.LNumber(sys.palfxvar(2, 1))
		case "bg.add.b":
			ln = lua.LNumber(sys.palfxvar(3, 1))
		case "bg.mul.r":
			ln = lua.LNumber(sys.palfxvar(4, 1))
		case "bg.mul.g":
			ln = lua.LNumber(sys.palfxvar(5, 1))
		case "bg.mul.b":
			ln = lua.LNumber(sys.palfxvar(6, 1))
		case "bg.color":
			ln = lua.LNumber(sys.palfxvar2(1, 1))
		case "bg.hue":
			ln = lua.LNumber(sys.palfxvar2(2, 1))
		case "bg.scroll":
			ln = lua.LNumber(sys.palfxvar2(3, 1))
		case "bg.invertall":
			ln = lua.LNumber(sys.palfxvar(-1, 1))
		case "all.time":
			ln = lua.LNumber(sys.palfxvar(0, 2))
		case "all.add.r":
			ln = lua.LNumber(sys.palfxvar(1, 2))
		case "all.add.g":
			ln = lua.LNumber(sys.palfxvar(2, 2))
		case "all.add.b":
			ln = lua.LNumber(sys.palfxvar(3, 2))
		case "all.mul.r":
			ln = lua.LNumber(sys.palfxvar(4, 2))
		case "all.mul.g":
			ln = lua.LNumber(sys.palfxvar(5, 2))
		case "all.mul.b":
			ln = lua.LNumber(sys.palfxvar(6, 2))
		case "all.color":
			ln = lua.LNumber(sys.palfxvar2(1, 2))
		case "all.hue":
			ln = lua.LNumber(sys.palfxvar2(2, 2))
		case "all.scroll":
			ln = lua.LNumber(sys.palfxvar2(3, 2))
		case "all.invertall":
			ln = lua.LNumber(sys.palfxvar(-1, 2))
		case "all.invertblend":
			ln = lua.LNumber(sys.palfxvar(-2, 2))
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(ln)
		return 1
	})
	luaRegister(l, "palNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.gi().palno))
		return 1
	})
	luaRegister(l, "parentDistX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistX(sys.debugWC.parent(true), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "parentDistY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistY(sys.debugWC.parent(true), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "parentDistZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistZ(sys.debugWC.parent(true), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "parentExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.parentExist()))
		return 1
	})
	luaRegister(l, "pauseTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.pauseTimeTrigger()))
		return 1
	})
	luaRegister(l, "physics", func(*lua.LState) int {
		s := sys.debugWC.ss.physics.TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	// pi (use math.pi)
	luaRegister(l, "playerIdExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.playerIDExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	luaRegister(l, "playerIndexExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.playerIndexExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	luaRegister(l, "playerNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.playerNo + 1))
		return 1
	})
	luaRegister(l, "playerNoExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.playerNoExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	luaRegister(l, "posX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.pos[0] - sys.cam.Pos[0]))
		return 1
	})
	luaRegister(l, "posY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.pos[1]))
		return 1
	})
	luaRegister(l, "posZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.pos[2]))
		return 1
	})
	luaRegister(l, "power", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.getPower()))
		return 1
	})
	luaRegister(l, "powerMax", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.powerMax))
		return 1
	})
	luaRegister(l, "prevAnim", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.prevAnimNo))
		return 1
	})
	luaRegister(l, "prevMoveType", func(*lua.LState) int {
		s := sys.debugWC.ss.prevMoveType.TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "prevStateNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ss.prevno))
		return 1
	})
	luaRegister(l, "prevStateType", func(*lua.LState) int {
		s := sys.debugWC.ss.prevStateType.TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "projCancelTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.projCancelTime(
			BytecodeInt(int32(numArg(l, 1)))).ToI()))
		return 1
	})
	luaRegister(l, "projClsnOverlap", func(l *lua.LState) int {
		idx := int(numArg(l, 1))
		pid := int32(numArg(l, 2))
		cboxStr := strings.ToLower(strArg(l, 3))

		var cbox int32
		switch cboxStr {
		case "clsn1":
			cbox = 1
		case "clsn2":
			cbox = 2
		case "size":
			cbox = 3
		default:
			l.RaiseError("Invalid collision box type: %s", cboxStr)
			l.Push(lua.LBool(false))
			return 1
		}
		l.Push(lua.LBool(sys.debugWC.projClsnOverlapTrigger(idx, pid, cbox)))
		return 1
	})
	// projContact (use projContactTime)
	luaRegister(l, "projContactTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.projContactTime(
			BytecodeInt(int32(numArg(l, 1)))).ToI()))
		return 1
	})
	// projGuarded (use projGuardedTime)
	luaRegister(l, "projGuardedTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.projGuardedTime(
			BytecodeInt(int32(numArg(l, 1)))).ToI()))
		return 1
	})
	// projHit (use projHitTime)
	luaRegister(l, "projHitTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.projHitTime(
			BytecodeInt(int32(numArg(l, 1)))).ToI()))
		return 1
	})
	luaRegister(l, "projVar", func(*lua.LState) int {
		var lv lua.LValue
		id := int32(numArg(l, 1))
		idx := int(numArg(l, 2))
		vname := strArg(l, 3)
		// Get projectile
		p := sys.debugWC.getSingleProj(id, idx, true)
		// Handle returns
		if p != nil {
			switch vname {
			case "accel x":
				lv = lua.LNumber(p.accel[0])
			case "accel y":
				lv = lua.LNumber(p.accel[1])
			case "accel z":
				lv = lua.LNumber(p.accel[2])
			case "anim":
				lv = lua.LNumber(p.animNo)
			case "animelem":
				lv = lua.LNumber(p.anim.curelem + 1)
			case "animprefix":
				if p.anim_ffx == "" {
					lv = lua.LString("s")
				} else {
					lv = lua.LString(p.anim_ffx)
				}
			case "angle":
				lv = lua.LNumber(p.rot.angle)
			case "angle x":
				lv = lua.LNumber(p.rot.xangle)
			case "angle y":
				lv = lua.LNumber(p.rot.yangle)
			case "attr":
				lv = lua.LString(attrString(p.hitdef.attr)) // Return string like HitDefAttr
			case "drawpal group":
				lv = lua.LNumber(sys.debugWC.projDrawPal(p)[0])
			case "drawpal index":
				lv = lua.LNumber(sys.debugWC.projDrawPal(p)[1])
			case "facing":
				lv = lua.LNumber(p.facing)
			case "guardflag":
				lv = lua.LString(flagString(p.hitdef.guardflag)) // Return string like HitDefVar
			case "highbound":
				lv = lua.LNumber(p.heightbound[1])
			case "hitflag":
				lv = lua.LString(flagString(p.hitdef.hitflag)) // Return string like HitDefVar
			case "lowbound":
				lv = lua.LNumber(p.heightbound[0])
			case "pausemovetime":
				lv = lua.LNumber(p.pausemovetime)
			case "pos x":
				lv = lua.LNumber(p.pos[0])
			case "pos y":
				lv = lua.LNumber(p.pos[1])
			case "pos z":
				lv = lua.LNumber(p.pos[2])
			case "projcancelanim":
				lv = lua.LNumber(p.cancelanim)
			case "projedgebound":
				lv = lua.LNumber(p.edgebound)
			case "projhitanim":
				lv = lua.LNumber(p.hitanim)
			case "projhits":
				lv = lua.LNumber(p.hits)
			case "projhitsmax":
				lv = lua.LNumber(p.totalhits)
			case "projid":
				lv = lua.LNumber(p.id)
			case "projlayerno":
				lv = lua.LNumber(p.layerno)
			case "projmisstime":
				lv = lua.LNumber(p.curmisstime)
			case "projpriority":
				lv = lua.LNumber(p.priority)
			case "projremove":
				lv = lua.LBool(p.remove)
			case "projremanim":
				lv = lua.LNumber(p.remanim)
			case "projremovetime":
				lv = lua.LNumber(p.removetime)
			case "projsprpriority":
				lv = lua.LNumber(p.sprpriority)
			case "projstagebound":
				lv = lua.LNumber(p.stagebound)
			case "remvelocity x":
				lv = lua.LNumber(p.remvelocity[0])
			case "remvelocity y":
				lv = lua.LNumber(p.remvelocity[1])
			case "remvelocity z":
				lv = lua.LNumber(p.remvelocity[2])
			case "scale x":
				lv = lua.LNumber(p.scale[0])
			case "scale y":
				lv = lua.LNumber(p.scale[1])
			case "shadow r":
				lv = lua.LNumber(p.shadow[0])
			case "shadow g":
				lv = lua.LNumber(p.shadow[1])
			case "shadow b":
				lv = lua.LNumber(p.shadow[2])
			case "supermovetime":
				lv = lua.LNumber(p.supermovetime)
			case "teamside":
				lv = lua.LNumber(p.hitdef.teamside + 1)
			case "time":
				lv = lua.LNumber(p.time)
			case "vel x":
				lv = lua.LNumber(p.velocity[0])
			case "vel y":
				lv = lua.LNumber(p.velocity[1])
			case "vel z":
				lv = lua.LNumber(p.velocity[2])
			case "velmul x":
				lv = lua.LNumber(p.velmul[0])
			case "velmul y":
				lv = lua.LNumber(p.velmul[1])
			case "velmul z":
				lv = lua.LNumber(p.velmul[2])
			case "xshear":
				lv = lua.LNumber(p.xshear)
			case "shader":
				lv = lua.LString(p.customShader.name)
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(lv)
		return 1
	})
	// rad (use math.rad)
	// random (use math.random)
	// randomRange (use math.random(min, max))
	luaRegister(l, "receivedDamage", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.receivedDmg))
		return 1
	})
	luaRegister(l, "receivedHits", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.receivedHits))
		return 1
	})
	luaRegister(l, "redLife", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.redLife))
		return 1
	})
	luaRegister(l, "reversalDefAttr", func(*lua.LState) int {
		str := attrString(sys.debugWC.hitdef.reversal_attr &^ (-1 << 31))
		l.Push(lua.LString(str))
		return 1
	})
	luaRegister(l, "rightEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rightEdge()))
		return 1
	})
	luaRegister(l, "rootDistX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistX(sys.debugWC.root(true), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "rootDistY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistY(sys.debugWC.root(true), sys.debugWC).ToI()))
		return 1
	})
	luaRegister(l, "rootDistZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.rdDistZ(sys.debugWC.root(true), sys.debugWC).ToI()))
		return 1
	})
	// round (use math.floor(x + 0.5))
	luaRegister(l, "roundNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.roundNo))
		return 1
	})
	luaRegister(l, "roundsExisted", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.roundsExisted()))
		return 1
	})
	luaRegister(l, "roundState", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.roundState()))
		return 1
	})
	luaRegister(l, "roundsWon", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.roundsWon()))
		return 1
	})
	luaRegister(l, "roundTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.tickCount))
		return 1
	})
	luaRegister(l, "runOrder", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.runOrderTrigger()))
		return 1
	})
	luaRegister(l, "scaleX", func(*lua.LState) int {
		if sys.debugWC.csf(CSF_angledraw) {
			l.Push(lua.LNumber(sys.debugWC.angleDrawScale[0]))
		} else {
			l.Push(lua.LNumber(1))
		}
		return 1
	})
	luaRegister(l, "scaleY", func(*lua.LState) int {
		if sys.debugWC.csf(CSF_angledraw) {
			l.Push(lua.LNumber(sys.debugWC.angleDrawScale[1]))
		} else {
			l.Push(lua.LNumber(1))
		}
		return 1
	})
	luaRegister(l, "scaleZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.zScale))
		return 1
	})
	luaRegister(l, "score", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.score()))
		return 1
	})
	luaRegister(l, "scoreTotal", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.scoreTotal()))
		return 1
	})
	luaRegister(l, "screenHeight", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.screenHeight()))
		return 1
	})
	luaRegister(l, "screenPosX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.screenPosX()))
		return 1
	})
	luaRegister(l, "screenPosY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.screenPosY()))
		return 1
	})
	luaRegister(l, "screenWidth", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.screenWidth()))
		return 1
	})
	luaRegister(l, "selfAnimExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.selfAnimExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	// selfCommand (use command after redirecting to the player)
	luaRegister(l, "selfStateNoExist", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.selfStatenoExist(
			BytecodeInt(int32(numArg(l, 1)))).ToB()))
		return 1
	})
	luaRegister(l, "shader", func(l *lua.LState) int {
		if !nilArg(l, 1) {
			shaderName := strings.ToLower(strArg(l, 1))
			l.Push(lua.LBool(sys.debugWC.customShader.name == shaderName))
		} else {
			l.Push(lua.LBool(sys.debugWC.customShader.name != ""))
		}
		return 1
	})
	luaRegister(l, "sign", func(*lua.LState) int {
		v, retv := float32(numArg(l, 1)), int32(0)
		if v < 0 {
			v = -1
		} else if v > 0 {
			v = 1
		} else {
			v = 0
		}
		retv = int32(v)
		l.Push(lua.LNumber(retv))
		return 1
	})
	// sin (use math.sin)
	luaRegister(l, "soundVar", func(*lua.LState) int {
		var lv lua.LValue
		id := int32(numArg(l, 1))
		vname := strArg(l, 2)
		var ch *SoundChannel
		c := sys.debugWC

		if id >= 0 {
			ch = sys.charSoundChannels[c.playerNo].Get(c.id, id)
		} else {
			for i := range sys.charSoundChannels[c.playerNo] {
				v := &sys.charSoundChannels[c.playerNo][i]
				if v.sfx != nil && v.IsPlaying() {
					ch = v
					break
				}
			}
		}

		if ch != nil && ch.sfx != nil {
			switch strings.ToLower(vname) {
			case "group":
				lv = lua.LNumber(ch.group)
			case "number":
				lv = lua.LNumber(ch.number)
			case "freqmul":
				lv = lua.LNumber(ch.sfx.freqmul)
			case "isplaying":
				lv = lua.LBool(ch.IsPlaying())
			case "length":
				if ch.streamer != nil {
					lv = lua.LNumber(ch.streamer.Len())
				} else {
					lv = lua.LNumber(0)
				}
			case "loopcount":
				if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
					lv = lua.LNumber(sl.loopcount)
				} else {
					lv = lua.LNumber(0)
				}
			case "loopend":
				if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
					lv = lua.LNumber(sl.loopend)
				} else {
					lv = lua.LNumber(0)
				}
			case "loopstart":
				if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
					lv = lua.LNumber(sl.loopstart)
				} else {
					lv = lua.LNumber(0)
				}
			case "pan":
				lv = lua.LNumber(ch.sfx.pan)
			case "position":
				if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
					lv = lua.LNumber(sl.Position())
				} else {
					lv = lua.LNumber(0)
				}
			case "priority":
				lv = lua.LNumber(ch.sfx.priority)
			case "samplerate":
				lv = lua.LNumber(float32(ch.sound.format.SampleRate))
			case "startposition":
				lv = lua.LNumber(ch.sfx.startPos)
			case "volumescale":
				lv = lua.LNumber(ch.sfx.volume / 256.0 * 100.0)
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
				break
			}
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "spritePlayerNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.spritePN + 1))
		return 1
	})
	luaRegister(l, "spriteVar", func(l *lua.LState) int {
		vname := strings.ToLower(strArg(l, 1))
		var lv lua.LValue
		// Check for valid sprite
		var spr *Sprite
		if sys.debugWC.anim != nil {
			spr = sys.debugWC.anim.spr
		}
		// Handle output
		if spr != nil {
			switch vname {
			case "group":
				lv = lua.LNumber(spr.Group)
			case "height":
				lv = lua.LNumber(spr.Size[1])
			case "image":
				lv = lua.LNumber(spr.Number)
			case "width":
				lv = lua.LNumber(spr.Size[0])
			case "xoffset":
				lv = lua.LNumber(spr.Offset[0])
			case "yoffset":
				lv = lua.LNumber(spr.Offset[1])
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(lv)
		return 1
	})
	luaRegister(l, "sprPriority", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.sprPriority))
		return 1
	})
	luaRegister(l, "stageBackEdgeDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.stageBackEdgeDist()))
		return 1
	})
	luaRegister(l, "stageBgVar", func(l *lua.LState) int {
		id := int32(numArg(l, 1))
		idx := int(numArg(l, 2))
		vname := strArg(l, 3)
		var ln lua.LNumber
		// Get stage background element
		bg := sys.debugWC.getSingleStageBg(id, idx, true)
		// Handle returns
		if bg != nil {
			switch strings.ToLower(vname) {
			case "actionno":
				ln = lua.LNumber(bg.actionno)
			case "animelem":
				ln = lua.LNumber(bg.anim.curelem)
			case "animelemtime":
				ln = lua.LNumber(bg.anim.curelemtime)
			case "animloopcount":
				ln = lua.LNumber(bg.anim.loopcount)
			case "animtime":
				ln = lua.LNumber(bg.anim.AnimTime())
			case "delta.x":
				ln = lua.LNumber(bg.delta[0])
			case "delta.y":
				ln = lua.LNumber(bg.delta[1])
			case "id":
				ln = lua.LNumber(bg.id)
			case "layerno":
				ln = lua.LNumber(bg.layerno)
			case "pos.x":
				ln = lua.LNumber(bg.bga.pos[0])
			case "pos.y":
				ln = lua.LNumber(bg.bga.pos[1])
			case "start.x":
				ln = lua.LNumber(bg.start[0])
			case "start.y":
				ln = lua.LNumber(bg.start[1])
			case "tile.x":
				ln = lua.LNumber(bg.anim.tile.xflag)
			case "tile.y":
				ln = lua.LNumber(bg.anim.tile.yflag)
			case "velocity.x":
				ln = lua.LNumber(bg.bga.vel[0])
			case "velocity.y":
				ln = lua.LNumber(bg.bga.vel[1])
			default:
				l.RaiseError("\nInvalid argument: %v\n", vname)
			}
		}
		l.Push(ln)
		return 1
	})
	luaRegister(l, "stageConst", func(*lua.LState) int {
		mv := sys.stage.constants[strings.ToLower(strArg(l, 1))]
		if mv.Type == VT_String {
			l.Push(lua.LString(mv.Str))
		} else {
			l.Push(lua.LNumber(mv.Num))
		}
		return 1
	})
	luaRegister(l, "stageFrontEdgeDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.stageFrontEdgeDist()))
		return 1
	})
	luaRegister(l, "stageTime", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.stage.stageTime))
		return 1
	})
	luaRegister(l, "stageVar", func(*lua.LState) int {
		switch strings.ToLower(strArg(l, 1)) {
		case "info.author":
			l.Push(lua.LString(sys.stage.author))
		case "info.displayname":
			l.Push(lua.LString(sys.stage.displayname))
		case "info.ikemenversion.major":
			l.Push(lua.LNumber(sys.stage.ikemenver[0]))
		case "info.ikemenversion.minor":
			l.Push(lua.LNumber(sys.stage.ikemenver[1]))
		case "info.ikemenversion.patch":
			l.Push(lua.LNumber(sys.stage.ikemenver[2]))
		case "info.mugenversion.major":
			l.Push(lua.LNumber(sys.stage.mugenver[0]))
		case "info.mugenversion.minor":
			l.Push(lua.LNumber(sys.stage.mugenver[1]))
		case "info.name":
			l.Push(lua.LString(sys.stage.name))
		case "camera.boundleft":
			l.Push(lua.LNumber(sys.stage.stageCamera.boundleft))
		case "camera.boundright":
			l.Push(lua.LNumber(sys.stage.stageCamera.boundright))
		case "camera.boundhigh":
			l.Push(lua.LNumber(sys.stage.stageCamera.boundhigh))
		case "camera.boundlow":
			l.Push(lua.LNumber(sys.stage.stageCamera.boundlow))
		case "camera.zboundtop":
			l.Push(lua.LNumber(sys.stage.stageCamera.zboundtop))
		case "camera.zboundbot":
			l.Push(lua.LNumber(sys.stage.stageCamera.zboundbot))
		case "camera.verticalfollow":
			l.Push(lua.LNumber(sys.stage.stageCamera.verticalfollow))
		case "camera.floortension":
			l.Push(lua.LNumber(sys.stage.stageCamera.floortension))
		case "camera.tensionhigh":
			l.Push(lua.LNumber(sys.stage.stageCamera.tensionhigh))
		case "camera.tensionlow":
			l.Push(lua.LNumber(sys.stage.stageCamera.tensionlow))
		case "camera.tension":
			l.Push(lua.LNumber(sys.stage.stageCamera.tension))
		case "camera.ztension":
			l.Push(lua.LNumber(sys.stage.stageCamera.ztension))
		case "camera.tensionvel":
			l.Push(lua.LNumber(sys.stage.stageCamera.tensionvel))
		case "camera.ztensionvel":
			l.Push(lua.LNumber(sys.stage.stageCamera.ztensionvel))
		case "camera.cuthigh":
			l.Push(lua.LNumber(sys.stage.stageCamera.cuthigh))
		case "camera.cutlow":
			l.Push(lua.LNumber(sys.stage.stageCamera.cutlow))
		case "camera.startzoom":
			l.Push(lua.LNumber(sys.stage.stageCamera.startzoom))
		case "camera.zoomout":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoomout))
		case "camera.zoomin":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoomin))
		case "camera.zoomindelay":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoomindelay))
		case "camera.zoominspeed":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoominspeed))
		case "camera.zoomoutspeed":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoomoutspeed))
		case "camera.yscrollspeed":
			l.Push(lua.LNumber(sys.stage.stageCamera.yscrollspeed))
		case "camera.ytension.enable":
			l.Push(lua.LBool(sys.stage.stageCamera.ytensionenable))
		case "camera.autocenter":
			l.Push(lua.LBool(sys.stage.stageCamera.autocenter))
		case "camera.zautocenter":
			l.Push(lua.LBool(sys.stage.stageCamera.zautocenter))
		case "camera.lowestcap":
			l.Push(lua.LBool(sys.stage.stageCamera.lowestcap))
		case "playerinfo.leftbound":
			l.Push(lua.LNumber(sys.stage.leftbound))
		case "playerinfo.rightbound":
			l.Push(lua.LNumber(sys.stage.rightbound))
		case "playerinfo.topbound":
			l.Push(lua.LNumber(sys.stage.topbound))
		case "playerinfo.botbound":
			l.Push(lua.LNumber(sys.stage.botbound))
		case "playerinfo.p1startx":
			l.Push(lua.LNumber(sys.stage.p[0].startx))
		case "playerinfo.p1starty":
			l.Push(lua.LNumber(sys.stage.p[0].starty))
		case "playerinfo.p2startx":
			l.Push(lua.LNumber(sys.stage.p[1].startx))
		case "playerinfo.p2starty":
			l.Push(lua.LNumber(sys.stage.p[1].starty))
		case "playerinfo.p1startz":
			l.Push(lua.LNumber(sys.stage.p[0].startz))
		case "playerinfo.p2startz":
			l.Push(lua.LNumber(sys.stage.p[1].startz))
		case "playerinfo.p1facing":
			l.Push(lua.LNumber(sys.stage.p[0].facing))
		case "playerinfo.p2facing":
			l.Push(lua.LNumber(sys.stage.p[1].facing))
		case "scaling.topz":
			l.Push(lua.LNumber(sys.stage.stageCamera.topz))
		case "scaling.botz":
			l.Push(lua.LNumber(sys.stage.stageCamera.botz))
		case "scaling.topscale":
			l.Push(lua.LNumber(sys.stage.stageCamera.ztopscale))
		case "scaling.botscale":
			l.Push(lua.LNumber(sys.stage.stageCamera.zbotscale))
		case "bound.screenleft":
			l.Push(lua.LNumber(sys.stage.screenleft))
		case "bound.screenright":
			l.Push(lua.LNumber(sys.stage.screenright))
		case "bound.zscreentop":
			l.Push(lua.LNumber(sys.stage.zscreentop))
		case "bound.zscreenbottom":
			l.Push(lua.LNumber(sys.stage.zscreenbottom))
		case "stageinfo.localcoord.x":
			l.Push(lua.LNumber(sys.stage.stageCamera.localcoord[0]))
		case "stageinfo.localcoord.y":
			l.Push(lua.LNumber(sys.stage.stageCamera.localcoord[1]))
		case "stageinfo.autoturn":
			l.Push(lua.LBool(sys.stage.autoturn))
		case "stageinfo.resetbg":
			l.Push(lua.LBool(sys.stage.resetbg))
		case "stageinfo.xscale":
			l.Push(lua.LNumber(sys.stage.scale[0]))
		case "stageinfo.yscale":
			l.Push(lua.LNumber(sys.stage.scale[1]))
		case "stageinfo.zoffset":
			l.Push(lua.LNumber(sys.stage.stageCamera.zoffset))
		case "stageinfo.zoffsetlink":
			l.Push(lua.LNumber(sys.stage.zoffsetlink))
		case "shadow.intensity":
			l.Push(lua.LNumber(sys.stage.sdw.intensity))
		case "shadow.color.r":
			l.Push(lua.LNumber(int32((sys.stage.sdw.color & 0xFF0000) >> 16)))
		case "shadow.color.g":
			l.Push(lua.LNumber(int32((sys.stage.sdw.color & 0xFF00) >> 8)))
		case "shadow.color.b":
			l.Push(lua.LNumber(int32(sys.stage.sdw.color & 0xFF)))
		case "shadow.yscale":
			l.Push(lua.LNumber(sys.stage.sdw.yscale))
		case "shadow.ydelta":
			l.Push(lua.LNumber(sys.stage.sdw.ydelta))
		case "shadow.fade.range.begin":
			l.Push(lua.LNumber(sys.stage.sdw.fadebgn))
		case "shadow.fade.range.end":
			l.Push(lua.LNumber(sys.stage.sdw.fadeend))
		case "shadow.xshear":
			l.Push(lua.LNumber(sys.stage.sdw.xshear))
		case "shadow.offset.x":
			l.Push(lua.LNumber(sys.stage.sdw.offset[0]))
		case "shadow.offset.y":
			l.Push(lua.LNumber(sys.stage.sdw.offset[1]))
		case "shadow.shader":
			l.Push(lua.LString(sys.stage.sdw.shader.name))
		case "reflection.intensity":
			l.Push(lua.LNumber(sys.stage.reflection.intensity))
		case "reflection.yscale":
			l.Push(lua.LNumber(sys.stage.reflection.yscale))
		case "reflection.ydelta":
			l.Push(lua.LNumber(sys.stage.reflection.ydelta))
		case "reflection.fade.range.begin":
			l.Push(lua.LNumber(sys.stage.reflection.fadebgn))
		case "reflection.fade.range.end":
			l.Push(lua.LNumber(sys.stage.reflection.fadeend))
		case "reflection.offset.x":
			l.Push(lua.LNumber(sys.stage.reflection.offset[0]))
		case "reflection.offset.y":
			l.Push(lua.LNumber(sys.stage.reflection.offset[1]))
		case "reflection.xshear":
			l.Push(lua.LNumber(sys.stage.reflection.xshear))
		case "reflection.color.r":
			l.Push(lua.LNumber(int32((sys.stage.reflection.color & 0xFF0000) >> 16)))
		case "reflection.color.g":
			l.Push(lua.LNumber(int32((sys.stage.reflection.color & 0xFF00) >> 8)))
		case "reflection.color.b":
			l.Push(lua.LNumber(int32(sys.stage.reflection.color & 0xFF)))
		case "reflection.shader":
			l.Push(lua.LString(sys.stage.reflection.shader.name))
		default:
			l.Push(lua.LString(""))
		}
		return 1
	})
	luaRegister(l, "standby", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.scf(SCF_standby)))
		return 1
	})
	luaRegister(l, "stateNo", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ss.no))
		return 1
	})
	luaRegister(l, "stateType", func(*lua.LState) int {
		s := sys.debugWC.ss.stateType.TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "sysFvar", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.sysFvarGet(int32(numArg(l, 1))).ToF()))
		return 1
	})
	luaRegister(l, "sysVar", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.sysVarGet(int32(numArg(l, 1))).ToI()))
		return 1
	})
	// string (use tostring)
	// tan (use math.tan)
	luaRegister(l, "teamLeader", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.teamLeader()))
		return 1
	})
	luaRegister(l, "teamMode", func(*lua.LState) int {
		s := sys.tmode[sys.debugWC.playerNo&1].TriggerValue()
		l.Push(lua.LString(s))
		return 1
	})
	luaRegister(l, "teamSide", func(*lua.LState) int {
		l.Push(lua.LNumber(int32(sys.debugWC.teamside) + 1))
		return 1
	})
	luaRegister(l, "teamSize", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.teamSize()))
		return 1
	})
	luaRegister(l, "ticksPerSecond", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.gameLogicSpeed()))
		return 1
	})
	luaRegister(l, "time", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ss.time))
		return 1
	})
	luaRegister(l, "timeElapsed", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.timeElapsed()))
		return 1
	})
	luaRegister(l, "timeMod", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.ss.time % int32(numArg(l, 1))))
		return 1
	})
	luaRegister(l, "timeRemaining", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.timeRemaining()))
		return 1
	})
	luaRegister(l, "timeTotal", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.timeTotal()))
		return 1
	})
	luaRegister(l, "topBoundBodyDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.topBoundBodyDist()))
		return 1
	})
	luaRegister(l, "topBoundDist", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.topBoundDist()))
		return 1
	})
	luaRegister(l, "topEdge", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.topEdge()))
		return 1
	})
	luaRegister(l, "uniqHitCount", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.uniqHitCount))
		return 1
	})
	luaRegister(l, "var", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.varGet(int32(numArg(l, 1))).ToI()))
		return 1
	})
	luaRegister(l, "velX", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.vel[0]))
		return 1
	})
	luaRegister(l, "velY", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.vel[1]))
		return 1
	})
	luaRegister(l, "velZ", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.vel[2]))
		return 1
	})
	luaRegister(l, "win", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.win()))
		return 1
	})
	luaRegister(l, "winClutch", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winClutch()))
		return 1
	})
	luaRegister(l, "winHyper", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winType(WT_Hyper)))
		return 1
	})
	luaRegister(l, "winKO", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winKO()))
		return 1
	})
	luaRegister(l, "winPerfect", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winPerfect()))
		return 1
	})
	luaRegister(l, "winSpecial", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winType(WT_Special)))
		return 1
	})
	luaRegister(l, "winTime", func(*lua.LState) int {
		l.Push(lua.LBool(sys.debugWC.winTime()))
		return 1
	})
	luaRegister(l, "xAngle", func(*lua.LState) int {
		if sys.debugWC.csf(CSF_angledraw) {
			l.Push(lua.LNumber(sys.debugWC.rot.xangle))
		} else {
			l.Push(lua.LNumber(0))
		}
		return 1
	})
	luaRegister(l, "xShear", func(*lua.LState) int {
		l.Push(lua.LNumber(sys.debugWC.xshear))
		return 1
	})
	luaRegister(l, "yAngle", func(*lua.LState) int {
		if sys.debugWC.csf(CSF_angledraw) {
			l.Push(lua.LNumber(sys.debugWC.rot.yangle))
		} else {
			l.Push(lua.LNumber(0))
		}
		return 1
	})
	luaRegister(l, "zoomVar", func(*lua.LState) int {
		var ln lua.LNumber
		switch strings.ToLower(strArg(l, 1)) {
		case "scale":
			ln = lua.LNumber(sys.zoom.curScale)
		case "pos.x":
			ln = lua.LNumber(sys.zoom.curPos[0])
		case "pos.y":
			ln = lua.LNumber(sys.zoom.curPos[1])
		case "lag":
			ln = lua.LNumber(sys.zoom.lag)
		case "endlag":
			ln = lua.LNumber(sys.zoom.endLag)
		case "time":
			ln = lua.LNumber(sys.zoom.time)
		default:
			l.RaiseError("\nInvalid argument: %v\n", strArg(l, 1))
		}
		l.Push(ln)
		return 1
	})
}

// Builds the retry prompt shown when RetryLoadOnError is enabled
func retryLoadMessage(err error) string {
	return strings.TrimSpace(err.Error()) + "\n\nThe file could not be loaded because of the error above.\n" +
		"This error may be recoverable. Have you fixed the file and want to retry?"
}
