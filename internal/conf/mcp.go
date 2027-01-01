package conf

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
)

// MCP is what AI agents may do and how they reach the desktop. It is read from the file "mcp".
type MCP struct {
	Full  bool   // or else basic access
	Port  int    // of the server on this computer, 0 for none
	Token string // what a program must send to that server
}

const minToken = 32

// LoadMCP reads the file. In doubt the access is basic and there is no server.
func LoadMCP() MCP {
	var m MCP
	err := Load(Path("mcp"), func(k, v string) error {
		switch k {
		case "access":
			if v != "basic" && v != "full" {
				return fmt.Errorf("access must be basic or full, not %q", v)
			}
			m.Full = v == "full"
		case "port":
			return SetInt(&m.Port, k, v, 0, 65535)
		case "token":
			if len(v) < minToken {
				return fmt.Errorf("the token is too short")
			}
			m.Token = v
		default:
			return fmt.Errorf("unknown key %q", k)
		}
		return nil
	})
	if err != nil {
		log.Print(err)
		return MCP{}
	}
	return m
}

// SetMCPToken writes a new token if there is none, or if a new one is wanted. Only the user can read it.
func SetMCPToken(renew bool) (string, error) {
	f, err := Open(Path("mcp"))
	if err != nil {
		return "", err
	}
	token := f.Get("token", "")
	if renew || len(token) < minToken {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		token = hex.EncodeToString(b)
		f.Set("token", token)
		if err := f.Save(); err != nil {
			return "", err
		}
	}
	return token, os.Chmod(Path("mcp"), 0o600)
}
