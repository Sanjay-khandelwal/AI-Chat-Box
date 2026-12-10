package dockerexecutor

import (
	"fmt"
	"path"
	"strconv"
	"strings"
)

func (runner *Runner) createArguments(containerName string, runtime Runtime) []string {
	configuration := runner.config
	arguments := []string{
		"create",
		"--pull", configuration.ImagePullPolicy,
		"--interactive",
		"--init",
		"--name", containerName,
		"--network", "none",
		"--read-only",
		"--user", configuration.SupervisorUser,
		"--workdir", "/",
		"--cpus", strconv.FormatFloat(configuration.CPULimit, 'f', -1, 64),
		"--memory", fmt.Sprintf("%dm", configuration.MemoryLimitMB),
		"--memory-swap", fmt.Sprintf("%dm", configuration.MemorySwapLimitMB),
		"--pids-limit", strconv.Itoa(configuration.PidsLimit),
		"--label", "ai-chat-box.execution=true",
		"--label", "ai-chat-box.execution.instance=" + runner.instanceID,
		"--tmpfs", tmpfsMount(
			configuration.WorkspacePath,
			configuration.WorkspaceSizeMB,
			[]string{
				"exec",
				"nosuid",
				"nodev",
				"mode=0700",
				"uid=" + ownerID(configuration.WorkspaceOwner),
				"gid=" + groupID(configuration.WorkspaceOwner),
			},
		),
		"--tmpfs", tmpfsMount(
			configuration.TemporaryPath,
			configuration.TemporarySizeMB,
			configuration.TemporaryOptions,
		),
	}
	for _, capability := range configuration.DropCapabilities {
		arguments = append(arguments, "--cap-drop", capability)
	}
	for _, option := range configuration.SecurityOptions {
		arguments = append(arguments, "--security-opt", option)
	}
	for key, value := range runtime.Environment {
		arguments = append(arguments, "--env", key+"="+value)
	}
	return arguments
}

func runtimeScript(workspace string, runtime Runtime) string {
	sourcePath := path.Join(workspace, runtime.SourceFilename)
	lines := []string{
		"set -e",
		"cat > " + shellQuote(sourcePath),
	}
	if len(runtime.CompileCommand) > 0 {
		lines = append(lines, shellQuoteCommand(runtime.CompileCommand))
	}
	lines = append(lines, "exec "+shellQuoteCommand(runtime.RunCommand))
	return strings.Join(lines, "\n")
}

func shellQuoteCommand(arguments []string) string {
	quoted := make([]string, len(arguments))
	for index, argument := range arguments {
		quoted[index] = shellQuote(argument)
	}
	return strings.Join(quoted, " ")
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func tmpfsMount(path string, sizeMB int, options []string) string {
	mountOptions := append([]string{"rw", fmt.Sprintf("size=%dm", sizeMB)}, options...)
	return path + ":" + strings.Join(mountOptions, ",")
}

func ownerID(owner string) string {
	parts := strings.SplitN(owner, ":", 2)
	if len(parts) == 0 || parts[0] == "" {
		return "10001"
	}
	return parts[0]
}

func groupID(owner string) string {
	parts := strings.SplitN(owner, ":", 2)
	if len(parts) < 2 || parts[1] == "" {
		return ownerID(owner)
	}
	return parts[1]
}
