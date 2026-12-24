package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceFileOutlineGoAST(t *testing.T) {
	dir := t.TempDir()
	src := `package demo

import "fmt"

type UserService struct {
	Host string
	Port int
}

type Runner interface {
	Run(id string) error
}

const DefaultPort = 8080

func NewUserService(host string, port int) *UserService {
	return &UserService{Host: host, Port: port}
}

func (u *UserService) Endpoint() string {
	return fmt.Sprintf("%s:%d", u.Host, u.Port)
}
`
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out, summary := workspaceFileOutline(dir, "service.go")
	if summary != "5 symbol(s)" {
		t.Fatalf("expected 5 symbol(s), got %q:\n%s", summary, out)
	}
	for _, want := range []string{
		"package demo, 1 imports",
		"L5-8  type UserService struct { Host, Port }",
		"L10-12  type Runner interface { Run() }",
		"L14  const DefaultPort",
		"L16-18  func NewUserService(host string, port int) *UserService",
		"L20-22  func (u *UserService) Endpoint() string",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in Go AST outline:\n%s", want, out)
		}
	}
}

func TestWorkspaceFileOutlineTypeScriptAndPython(t *testing.T) {
	dir := t.TempDir()
	tsSrc := `export interface Config {
  host: string;
  port: number;
}

export async function connect(cfg: Config): Promise<void> {
  const url = cfg.host;
  if (url) {
    console.log(url);
  }
}

export const helper = (x: number) => {
  return x * 2;
};
`
	pySrc := `class Worker:
    def __init__(self, name):
        self.name = name

    async def process(self, item):
        return item

def main():
    return Worker("a")
`
	if err := os.WriteFile(filepath.Join(dir, "client.ts"), []byte(tsSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "worker.py"), []byte(pySrc), 0o600); err != nil {
		t.Fatal(err)
	}

	tsOut, _ := workspaceFileOutline(dir, "client.ts")
	for _, want := range []string{
		"L1-4  export interface Config",
		"L6-11  export async function connect(cfg: Config): Promise<void>",
		"L13-15  export const helper = (x: number) =>",
	} {
		if !strings.Contains(tsOut, want) {
			t.Fatalf("missing %q in TS outline:\n%s", want, tsOut)
		}
	}
	if strings.Contains(tsOut, "const url") {
		t.Fatalf("expected nested local const to be omitted:\n%s", tsOut)
	}

	pyOut, _ := workspaceFileOutline(dir, "worker.py")
	for _, want := range []string{
		"L1-6  class Worker",
		"L2-3    def __init__(self, name)",
		"L5-6    async def process(self, item)",
		"L8-9  def main()",
	} {
		if !strings.Contains(pyOut, want) {
			t.Fatalf("missing %q in Python outline:\n%s", want, pyOut)
		}
	}
}
