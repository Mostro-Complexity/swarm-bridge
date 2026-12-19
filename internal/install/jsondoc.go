package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// doc 是保持键顺序的 JSON 对象；不认识的值原样保留。
type doc struct {
	keys []string
	m    map[string]json.RawMessage
}

func newDoc() *doc { return &doc{m: map[string]json.RawMessage{}} }

func parseDoc(b []byte) (*doc, error) {
	d := newDoc()
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\ufeff")))
	if len(b) == 0 {
		return d, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim('{') {
		return nil, errors.New("不是 JSON 对象")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		d.set(k, v)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err == nil {
		return nil, errors.New("JSON 对象后面还有内容")
	}
	return d, nil
}

func (d *doc) set(k string, v json.RawMessage) {
	if _, ok := d.m[k]; !ok {
		d.keys = append(d.keys, k)
	}
	d.m[k] = v
}

func (d *doc) del(k string) {
	if _, ok := d.m[k]; !ok {
		return
	}
	delete(d.m, k)
	for i, x := range d.keys {
		if x == k {
			d.keys = append(d.keys[:i], d.keys[i+1:]...)
			break
		}
	}
}

func (d *doc) child(k string) (*doc, error) {
	v, ok := d.m[k]
	if !ok {
		return newDoc(), nil
	}
	return parseDoc(v)
}

// enc 编码时不转义 < > &。
func enc(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

func (d *doc) raw() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range d.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(enc(k))
		b.WriteByte(':')
		b.Write(d.m[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}

func (d *doc) pretty() []byte {
	var b bytes.Buffer
	if err := json.Indent(&b, d.raw(), "", "  "); err != nil {
		return d.raw()
	}
	b.WriteByte('\n')
	return b.Bytes()
}

func rawArray(items []json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('[')
	for i, v := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(v)
	}
	b.WriteByte(']')
	return b.Bytes()
}

func ours(raw json.RawMessage) bool {
	var h struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if json.Unmarshal(raw, &h) != nil {
		return false
	}
	line := h.Command + " " + strings.Join(h.Args, " ")
	return strings.Contains(line, "swarm-bridge") && (strings.Contains(line+" ", " hook ") || strings.Contains(line+" ", " listen "))
}

// stripGroup 去掉一组里属于我们的 hook；整组都是我们的返回 nil。
func stripGroup(g json.RawMessage) (rest json.RawMessage, found bool) {
	d, err := parseDoc(g)
	if err != nil {
		return g, false
	}
	var hooks []json.RawMessage
	if json.Unmarshal(d.m["hooks"], &hooks) != nil {
		return g, false
	}
	var keep []json.RawMessage
	for _, h := range hooks {
		if ours(h) {
			found = true
		} else {
			keep = append(keep, h)
		}
	}
	switch {
	case !found:
		return g, false
	case len(keep) == 0:
		return nil, true
	}
	d.set("hooks", rawArray(keep))
	return d.raw(), true
}

// editHooks 更新 root["hooks"]：want 里的事件各放一组我们的条目，其余事件里我们的条目删掉。
// 已有条目原地替换、新条目排在最后，这样别的工具在 Codex 里按位置记录的信任不会错位。
func editHooks(root *doc, events []string, want map[string]json.RawMessage) error {
	hooks, err := root.child("hooks")
	if err != nil {
		return err
	}
	all := append([]string{}, hooks.keys...)
	for _, e := range events {
		if _, ok := hooks.m[e]; !ok && want[e] != nil {
			all = append(all, e)
		}
	}
	changed := false
	for _, e := range all {
		var groups []json.RawMessage
		if v, ok := hooks.m[e]; ok {
			if err := json.Unmarshal(v, &groups); err != nil {
				continue
			}
		}
		var out []json.RawMessage
		placed, had := false, false
		for _, g := range groups {
			rest, found := stripGroup(g)
			had = had || found
			if found && want[e] != nil && !placed {
				if rest != nil {
					out = append(out, rest)
				}
				out = append(out, want[e])
				placed = true
				continue
			}
			if rest != nil {
				out = append(out, rest)
			}
		}
		if want[e] != nil && !placed {
			out = append(out, want[e])
		}
		if !had && want[e] == nil {
			continue
		}
		changed = true
		if len(out) == 0 {
			hooks.del(e)
		} else {
			hooks.set(e, rawArray(out))
		}
	}
	if !changed {
		return nil
	}
	if len(hooks.keys) == 0 {
		root.del("hooks")
	} else {
		root.set("hooks", hooks.raw())
	}
	return nil
}

// editServer 增删 root["mcpServers"]["swarm"]；同名但不是我们的服务器不动。
func editServer(root *doc, server json.RawMessage) (conflict bool, err error) {
	servers, err := root.child("mcpServers")
	if err != nil {
		return false, err
	}
	if old, ok := servers.m["swarm"]; ok && !strings.Contains(string(old), "swarm-bridge") {
		return true, nil
	}
	if server == nil {
		if _, ok := servers.m["swarm"]; !ok {
			return false, nil
		}
		servers.del("swarm")
	} else {
		servers.set("swarm", server)
	}
	if len(servers.keys) == 0 {
		root.del("mcpServers")
	} else {
		root.set("mcpServers", servers.raw())
	}
	return false, nil
}
