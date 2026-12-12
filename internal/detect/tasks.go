package detect

import (
	"encoding/json"
	"strings"
)

// detectCommands works out how to install dependencies and run tests,
// in the order a new contributor would try them.
func (p *Project) detectCommands() {
	var setup, test []string
	addS := func(c string) {
		for _, x := range setup {
			if x == c {
				return
			}
		}
		setup = append(setup, c)
	}

	// --- node
	if p.has("package.json") {
		pm := "npm"
		switch {
		case p.Tools["pnpm"] != nil:
			pm = "pnpm"
		case p.Tools["yarn"] != nil:
			pm = "yarn"
		case p.Tools["bun"] != nil:
			pm = "bun"
		}
		if p.need(pm).Provided != "" && (pm == "pnpm" || pm == "yarn") {
			addS("corepack enable")
		}
		switch pm {
		case "pnpm":
			addS("pnpm install --frozen-lockfile")
		case "yarn":
			if r := p.Tools["yarn"].Primary(); r != nil && strings.HasPrefix(r.Constraint, "1") {
				addS("yarn install --frozen-lockfile")
			} else {
				addS("yarn install --immutable")
			}
		case "bun":
			addS("bun install")
		default:
			if p.has("package-lock.json") || p.has("npm-shrinkwrap.json") {
				addS("npm ci")
			} else {
				addS("npm install")
			}
		}
		if c, ok := p.read("package.json"); ok {
			var pj packageJSON
			if json.Unmarshal([]byte(c), &pj) == nil {
				if t, ok := pj.Scripts["test"]; ok && !strings.Contains(t, "no test specified") {
					if pm == "npm" {
						test = append(test, "npm test")
					} else {
						test = append(test, pm+" test")
					}
				}
			}
		}
	}
	if p.has("deno.json") || p.has("deno.jsonc") {
		test = append(test, "deno test")
	}

	// --- python
	switch {
	case p.Tools["uv"] != nil && p.has("uv.lock"):
		addS("uv sync")
	case p.Tools["poetry"] != nil:
		addS("poetry install")
	case p.Tools["pipenv"] != nil:
		addS("pipenv install --dev")
	case p.Tools["pdm"] != nil:
		addS("pdm install")
	case p.has("requirements-dev.txt"):
		addS("pip install -r requirements-dev.txt")
	case p.has("requirements.txt"):
		addS("pip install -r requirements.txt")
	case p.has("pyproject.toml") || p.has("setup.py"):
		addS("pip install -e .")
	}
	if p.stackSeen["python"] {
		runner := ""
		switch {
		case p.Tools["uv"] != nil && p.has("uv.lock"):
			runner = "uv run "
		case p.Tools["poetry"] != nil:
			runner = "poetry run "
		case p.Tools["pipenv"] != nil:
			runner = "pipenv run "
		}
		switch {
		case p.has("tox.ini") && runner == "":
			test = append(test, "tox")
		case p.Deps.Python["pytest"]:
			test = append(test, runner+"pytest")
		case p.stackSeen["python"] && !p.stackSeen["node"] && !p.stackSeen["go"]:
			test = append(test, runner+"python -m unittest discover")
		}
	}

	// --- go / rust / ruby / java / php / dotnet / elixir
	if p.has("go.mod") {
		addS("go mod download")
		test = append(test, "go test ./...")
	}
	if p.has("Cargo.toml") {
		addS("cargo fetch")
		test = append(test, "cargo test")
	}
	if p.has("Gemfile") {
		addS("bundle install")
		switch {
		case p.Deps.Ruby["rspec"] || p.Deps.Ruby["rspec-rails"] || p.Deps.Ruby["rspec-core"]:
			test = append(test, "bundle exec rspec")
		case p.Deps.Ruby["rails"] || p.Deps.Ruby["railties"]:
			test = append(test, "bin/rails test")
		case p.has("Rakefile"):
			test = append(test, "bundle exec rake test")
		}
	}
	if p.has("pom.xml") {
		if p.has("mvnw") {
			test = append(test, "./mvnw -B test")
		} else {
			test = append(test, "mvn -B test")
		}
	}
	if p.has("build.gradle") || p.has("build.gradle.kts") {
		if p.has("gradlew") {
			test = append(test, "./gradlew test")
		} else {
			test = append(test, "gradle test")
		}
	}
	if p.has("composer.json") {
		addS("composer install")
		if p.scripts["test"] {
			test = append(test, "composer test")
		} else if p.has("phpunit.xml") || p.has("phpunit.xml.dist") {
			test = append(test, "vendor/bin/phpunit")
		}
	}
	if p.stackSeen["dotnet"] {
		test = append(test, "dotnet test")
	}
	if p.has("mix.exs") {
		addS("mix deps.get")
		test = append(test, "mix test")
	}

	// A `make test` / `just test` / `task test` target is the project's own
	// answer to "how do I run the tests" and wins over guesses.
	if p.hasMakeTarget("test") {
		test = append([]string{"make test"}, test...)
	} else if p.has("justfile") && p.scripts["test"] {
		test = append([]string{"just test"}, test...)
	} else if (p.has("Taskfile.yml") || p.has("Taskfile.yaml")) && p.scripts["test"] {
		test = append([]string{"task test"}, test...)
	}
	p.Setup, p.Test = setup, test
}

func (p *Project) hasMakeTarget(name string) bool {
	c, ok := p.read("Makefile")
	if !ok {
		return false
	}
	for _, line := range strings.Split(c, "\n") {
		if strings.HasPrefix(line, name+":") || strings.HasPrefix(line, name+" :") {
			return true
		}
	}
	return false
}
