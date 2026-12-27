package need

import (
	"fmt"
	"os/exec"
	"runtime"
)

func Missing(bin string) string {
	if bin == "" {
		return ""
	}
	if _, err := exec.LookPath(bin); err == nil {
		return ""
	}
	return fmt.Sprintf("%s not found — %s", bin, Install(bin))
}

func Install(bin string) string {
	brew, apt, extra := hint(bin)
	switch runtime.GOOS {
	case "darwin":
		if brew != "" {
			return "brew install " + brew
		}
	case "linux":
		if apt != "" {
			return "apt install " + apt
		}
	}
	if extra != "" {
		return extra
	}
	if brew != "" {
		return "install " + brew
	}
	return "install " + bin + " and put it on PATH"
}

func hint(bin string) (brew, apt, extra string) {
	switch bin {
	case "ctags", "universal-ctags":
		return "universal-ctags", "universal-ctags", ""
	case "gopls":
		return "", "", "go install golang.org/x/tools/gopls@v0.21.1"
	case "rust-analyzer":
		return "rust-analyzer", "rust-analyzer", "rustup component add rust-analyzer"
	case "zls":
		return "zls", "", "https://github.com/zigtools/zls"
	case "elixir-ls":
		return "elixir-ls", "", "mix escript.install hex elixir_ls"
	case "clangd":
		return "llvm", "clangd", ""
	case "typescript-language-server":
		return "", "", "npm i -g typescript-language-server typescript"
	case "prettier":
		return "", "", "npm i -g prettier"
	case "ruff":
		return "ruff", "ruff", "pip install ruff"
	case "rustfmt":
		return "", "", "rustup component add rustfmt"
	case "gofmt":
		return "go", "golang-go", "install Go"
	default:
		return bin, bin, ""
	}
}
