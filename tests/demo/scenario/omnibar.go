package scenario

import "time"

// demoAgent is the program every omnibar alias starts: a canned stand-in, never a real CLI.
const demoAgent = "demo-agent"

// omnibarBundle seeds grouped aliases, the directories they point at and two user slash
// commands, for the "start an agent from the omnibar" tour.
func omnibarBundle(ref time.Time) Bundle {
	return Bundle{
		Agents:   []Agent{{Name: demoAgent, Idle: "agent-idle.txt", Result: "agent-working.txt"}},
		Programs: []Program{{ID: demoAgent, Label: "Demo agent", Command: demoAgent, Description: "Canned stand-in used in the tours"}},
		HomeRepos: []HomeRepo{
			{Dir: "shop/checkout-service", Repo: repoCheckout},
			{Dir: "shop/storefront", Repo: repoStorefront},
			{Dir: "shop/infra-modules", Repo: repoInfra},
			{Dir: "shop/search-service", Repo: repoSearch},
		},
		Aliases: []Alias{
			{Name: "shop", Group: "Shop", Description: "Checkout service", Path: "~/shop/checkout-service", Program: demoAgent, Tags: []string{"Shop"}},
			{Name: "shop-web", Group: "Shop", Description: "Storefront web app", Path: "~/shop/storefront", Program: demoAgent, Tags: []string{"Shop"}},
			{Name: "infra", Group: "Infrastructure", Description: "Deployment modules", Path: "~/shop/infra-modules", Program: demoAgent, Tags: []string{"Infra"}},
		},
		HomeFiles: []HomeFile{
			slashCommand(ref, "ship-check", "Run the tests and lint before opening a pull request"),
			slashCommand(ref, "triage-flaky", "Reproduce an intermittent test failure and name its cause"),
		},
	}
}

// slashCommand is a user slash command file below ~/.claude/commands.
func slashCommand(ref time.Time, name, description string) HomeFile {
	return HomeFile{
		Path:    "commands/" + name + ".md",
		Body:    "---\ndescription: " + description + "\n---\n\n" + description + ".\n",
		ModTime: ago(ref, 72*time.Hour),
	}
}
