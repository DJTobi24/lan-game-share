package main

import (
	"errors"
	"fmt"
	"strings"
)

// VDF ist Valves Textformat für libraryfolders.vdf und appmanifest_*.acf.
// Die Reihenfolge der Schlüssel bleibt erhalten.
type VDF struct {
	Key   string `json:"k"`
	Value string `json:"v,omitempty"`
	Kids  []*VDF `json:"c,omitempty"`
	IsMap bool   `json:"m,omitempty"`
}

func (n *VDF) Get(key string) *VDF {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if strings.EqualFold(k.Key, key) {
			return k
		}
	}
	return nil
}

func (n *VDF) Str(key string) string {
	if c := n.Get(key); c != nil {
		return c.Value
	}
	return ""
}

func (n *VDF) add(key, value string) { n.Kids = append(n.Kids, &VDF{Key: key, Value: value}) }

func parseVDF(s string) (*VDF, error) {
	p := &vdfParser{s: strings.TrimPrefix(s, "\ufeff")}
	root := &VDF{IsMap: true}
	if err := p.block(root, 0); err != nil {
		return nil, err
	}
	return root, nil
}

type vdfParser struct {
	s string
	i int
}

// token liefert '{', '}', 's' (Text) oder 0 (Ende).
func (p *vdfParser) token() (byte, string, error) {
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.i++
		case c == '/' && p.i+1 < len(p.s) && p.s[p.i+1] == '/':
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case c == '{' || c == '}':
			p.i++
			return c, "", nil
		case c == '"':
			p.i++
			var b strings.Builder
			for p.i < len(p.s) {
				c := p.s[p.i]
				p.i++
				if c == '"' {
					return 's', b.String(), nil
				}
				if c == '\\' && p.i < len(p.s) {
					e := p.s[p.i]
					p.i++
					switch e {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					default:
						b.WriteByte(e)
					}
					continue
				}
				b.WriteByte(c)
			}
			return 0, "", errors.New("vdf: Text nicht abgeschlossen")
		default:
			st := p.i
			for p.i < len(p.s) && !strings.ContainsRune(" \t\r\n{}\"", rune(p.s[p.i])) {
				p.i++
			}
			return 's', p.s[st:p.i], nil
		}
	}
	return 0, "", nil
}

func (p *vdfParser) block(n *VDF, depth int) error {
	if depth > 32 {
		return errors.New("vdf: zu tief verschachtelt")
	}
	for {
		t, key, err := p.token()
		if err != nil {
			return err
		}
		if t == '}' && depth > 0 || t == 0 && depth == 0 {
			return nil
		}
		if t != 's' {
			return fmt.Errorf("vdf: unerwartetes Zeichen bei %d", p.i)
		}
		t, val, err := p.token()
		if err != nil {
			return err
		}
		switch t {
		case 's':
			n.add(key, val)
		case '{':
			kid := &VDF{Key: key, IsMap: true}
			if err := p.block(kid, depth+1); err != nil {
				return err
			}
			n.Kids = append(n.Kids, kid)
		default:
			return fmt.Errorf("vdf: Wert für %q fehlt", key)
		}
	}
}

var vdfEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", "")

func (n *VDF) write(b *strings.Builder, depth int) {
	ind := strings.Repeat("\t", depth)
	for _, k := range n.Kids {
		if k.IsMap {
			fmt.Fprintf(b, "%s\"%s\"\n%s{\n", ind, vdfEscape.Replace(k.Key), ind)
			k.write(b, depth+1)
			fmt.Fprintf(b, "%s}\n", ind)
		} else {
			fmt.Fprintf(b, "%s\"%s\"\t\t\"%s\"\n", ind, vdfEscape.Replace(k.Key), vdfEscape.Replace(k.Value))
		}
	}
}

func (n *VDF) String() string {
	var b strings.Builder
	n.write(&b, 0)
	return b.String()
}
