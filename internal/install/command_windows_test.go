package install

import "os"

func writeTestCommand(target, link string) error {
	return os.WriteFile(link, []byte(commandContents(target)), 0o644)
}

func readTestCommand(link string) (string, error) {
	data, err := os.ReadFile(link)
	return commandTarget(string(data)), err
}
