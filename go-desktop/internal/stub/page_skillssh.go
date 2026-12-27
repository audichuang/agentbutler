package stub

// The locks and the agents are the built-in recordings.
func init() {
	serve("GET skills-market/search", "skillssh/search")
	// The link of the tests installs pdf, their page any other skill.
	serve("POST skills/install", "skillssh/install", about{`"skills":["pdf"]`, "deeplink/install"})
}
