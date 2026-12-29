// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package services

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"

	"go.jetify.com/devbox/internal/boxcli/usererr"
	"go.jetify.com/devbox/internal/cuecfg"
	"go.jetify.com/devbox/internal/xdg"
)

const (
	processComposeLogfile         = ".devbox/compose.log"
	processComposeInternalLogfile = ".devbox/process-compose.log"
	fileLockTimeout               = 5 * time.Second
	fileLockRetryInterval         = 50 * time.Millisecond
)

type instance struct {
	Pid  int `json:"pid"`
	Port int `json:"port"`
}

type instanceMap = map[string]instance

type globalProcessComposeConfig struct {
	Instances instanceMap
	Path      string   `json:"-"`
	File      *os.File `json:"-"`
}

type ProcessComposeOpts struct {
	BinPath            string
	ExtraFlags         []string
	Background         bool
	ProcessComposePort int
}

func newGlobalProcessComposeConfig() *globalProcessComposeConfig {
	return &globalProcessComposeConfig{Instances: map[string]instance{}}
}

func globalProcessComposeJSONPath() (string, error) {
	path := xdg.DataSubpath(filepath.Join("devbox", "global"))
	return filepath.Join(path, "process-compose.json"), errors.WithStack(os.MkdirAll(path, 0o755))
}

func readGlobalProcessComposeJSON(file *os.File) *globalProcessComposeConfig {
	config := newGlobalProcessComposeConfig()

	err := errors.WithStack(cuecfg.ParseFile(file.Name(), &config.Instances))
	if err != nil {
		return config
	}
	config.Path = file.Name()
	return config
}

func writeGlobalProcessComposeJSON(config *globalProcessComposeConfig, file *os.File) error {
	// convert config to json using cue
	json, err := cuecfg.MarshalJSON(config.Instances)
	if err != nil {
		return fmt.Errorf("failed to convert config to json: %w", err)
	}

	if err := file.Truncate(0); err != nil {
		return fmt.Errorf("failed to truncate global config file: %w", err)
	}

	if _, err := file.Write(json); err != nil {
		return fmt.Errorf("failed to write global config file: %w", err)
	}

	return nil
}

func openGlobalConfigFile() (*os.File, error) {
	configPath, err := globalProcessComposeJSONPath()
	if err != nil {
		return nil, fmt.Errorf("failed to get config path: %w", err)
	}

	globalConfigFile, err := os.OpenFile(configPath, os.O_WRONLY|os.O_CREATE, 0o664)
	if err != nil {
		return nil, fmt.Errorf("failed to open config file: %w", err)
	}

	err = lockFile(globalConfigFile)
	if err != nil {
		return nil, fmt.Errorf("failed to lock file: %w", err)
	}

	return globalConfigFile, nil
}

func StartProcessManager(
	w io.Writer,
	requestedServices []string,
	availableServices Services,
	projectDir string,
	processComposeConfig ProcessComposeOpts,
) error {
	// Check if process-compose is already running
	if ProcessManagerIsRunning(projectDir) {
		return fmt.Errorf("process-compose is already running. To stop it, run `devbox services stop`")
	}

	// Get the file and lock it right at the start

	configFile, err := openGlobalConfigFile()
	if err != nil {
		return err
	}

	defer configFile.Close()

	// Read the global config file
	config := readGlobalProcessComposeJSON(configFile)
	config.File = configFile

	port, err := selectPort(processComposeConfig.ProcessComposePort)
	if err != nil {
		return fmt.Errorf("failed to select port: %v", err)
	}

	// Start building the process-compose command
	flags := []string{"-p", strconv.Itoa(port), "--log-file", filepath.Join(projectDir, processComposeInternalLogfile)}
	upCommand := []string{"up"}

	if len(requestedServices) > 0 {
		flags = append(requestedServices, flags...)
		flags = append(upCommand, flags...)
		fmt.Fprintf(w, "Starting services: %s \n", strings.Join(requestedServices, ", "))
	} else {
		services := []string{}
		for k := range availableServices {
			services = append(services, k)
		}
		fmt.Fprintf(w, "Starting all services: %s \n", strings.Join(services, ", "))
	}

	seenPCFiles := make(map[string]bool)
	for _, s := range availableServices {
		if !seenPCFiles[s.ProcessComposePath] {
			// Only add -f flag if we haven't seen this file path before
			flags = append(flags, "-f", s.ProcessComposePath)
			seenPCFiles[s.ProcessComposePath] = true
		}
	}

	flags = append(flags, processComposeConfig.ExtraFlags...)

	if processComposeConfig.Background {
		flags = append(flags, "-t=false")
		cmd := exec.Command(processComposeConfig.BinPath, flags...)
		return runProcessManagerInBackground(cmd, config, port, projectDir, w)
	}

	cmd := exec.Command(processComposeConfig.BinPath, flags...)
	return runProcessManagerInForeground(cmd, config, port, projectDir, w)
}

func runProcessManagerInForeground(cmd *exec.Cmd, config *globalProcessComposeConfig, port int, projectDir string, w io.Writer) error {
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start process-compose: %w", err)
	}

	projectConfig := instance{
		Pid:  cmd.Process.Pid,
		Port: port,
	}

	config.Instances[projectDir] = projectConfig

	err := writeGlobalProcessComposeJSON(config, config.File)
	if err != nil {
		return err
	}

	// We're waiting now, so we can unlock the file
	config.File.Close()

	waitErr := cmd.Wait()
	// Remove our entry regardless of how process-compose exited, so a stale
	// PID isn't left behind in the global config.
	cleanupErr := removeGlobalInstance(projectDir, cmd.Process.Pid)
	if waitErr != nil {
		if waitErr.Error() == "exit status 1" {
			fmt.Fprintf(w, "Process-compose was terminated remotely, %s\n", waitErr.Error())
			return nil
		}
		return waitErr
	}
	return cleanupErr
}

// removeGlobalInstance removes projectDir's entry from the global config if it
// still refers to the process with the given pid.
func removeGlobalInstance(projectDir string, pid int) error {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return err
	}
	defer configFile.Close()

	config := readGlobalProcessComposeJSON(configFile)
	if config.Instances[projectDir].Pid != pid {
		return nil
	}
	delete(config.Instances, projectDir)
	return writeGlobalProcessComposeJSON(config, configFile)
}

func runProcessManagerInBackground(cmd *exec.Cmd, config *globalProcessComposeConfig, port int, projectDir string, w io.Writer) error {
	logdir := filepath.Join(projectDir, processComposeLogfile)
	logfile, err := os.OpenFile(logdir, os.O_CREATE|os.O_WRONLY|os.O_APPEND|os.O_TRUNC, 0o664)
	if err != nil {
		return fmt.Errorf("failed to open process-compose log file: %w", err)
	}

	cmd.Stdout = logfile
	cmd.Stderr = logfile

	// These attributes set the process group ID to the process ID of process-compose
	// Starting in it's own process group means it won't be terminated if the shell crashes
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
		Pgid:    0,
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start process-compose: %w", err)
	}

	fmt.Fprintf(w, "Process-compose is now running on port %d\n", port)
	fmt.Fprintf(w, "To stop your services, run `devbox services stop`\n")

	projectConfig := instance{
		Pid:  cmd.Process.Pid,
		Port: port,
	}

	config.Instances[projectDir] = projectConfig

	err = writeGlobalProcessComposeJSON(config, config.File)
	if err != nil {
		return fmt.Errorf("failed to write global process-compose config: %w", err)
	}

	return nil
}

func StopProcessManager(ctx context.Context, projectDir string, w io.Writer) error {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return err
	}

	defer configFile.Close()

	config := readGlobalProcessComposeJSON(configFile)

	project, ok := config.Instances[projectDir]
	if !ok {
		return fmt.Errorf("process-compose is not running or it's config is missing. To start it, run `devbox services up`")
	}

	defer func() {
		delete(config.Instances, projectDir)
		err = writeGlobalProcessComposeJSON(config, configFile)
	}()

	pid, _ := os.FindProcess(project.Pid)
	err = pid.Signal(os.Interrupt)
	if err != nil {
		return fmt.Errorf("process-compose is not running. To start it, run `devbox services up`")
	}

	fmt.Fprintf(w, "Process-compose stopped successfully.\n")
	return nil
}

func StopAllProcessManagers(ctx context.Context, w io.Writer) error {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return err
	}

	defer configFile.Close()

	config := readGlobalProcessComposeJSON(configFile)

	for _, project := range config.Instances {
		pid, _ := os.FindProcess(project.Pid)
		err := pid.Signal(os.Interrupt)
		if err != nil {
			fmt.Printf("process-compose is not running. To start it, run `devbox services up`")
		}
	}

	config.Instances = make(map[string]instance)

	err = writeGlobalProcessComposeJSON(config, configFile)
	if err != nil {
		return fmt.Errorf("failed to write global process-compose config: %w", err)
	}

	return nil
}

func AttachToProcessManager(ctx context.Context, w io.Writer, projectDir string, processComposeConfig ProcessComposeOpts) error {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return err
	}

	config := readGlobalProcessComposeJSON(configFile)
	configFile.Close() // release the lock as this command is long running

	project, ok := config.Instances[projectDir]
	if !ok {
		return fmt.Errorf("process-compose is not running for this project. To start it, run `devbox services up`")
	}

	flags := []string{"attach", "-p", strconv.Itoa(project.Port)}
	cmd := exec.Command(processComposeConfig.BinPath, flags...)

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	return cmd.Run()
}

func ProcessManagerIsRunning(projectDir string) bool {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return false
	}

	defer configFile.Close()

	config := readGlobalProcessComposeJSON(configFile)

	project, ok := config.Instances[projectDir]
	if !ok {
		return false
	}

	process, _ := os.FindProcess(project.Pid)

	err = process.Signal(syscall.Signal(0))
	if err != nil {
		delete(config.Instances, projectDir)
		_ = writeGlobalProcessComposeJSON(config, configFile)
		return false
	}
	return true
}

func GetProcessManagerPort(projectDir string) (int, error) {
	configFile, err := openGlobalConfigFile()
	if err != nil {
		return 0, err
	}
	defer configFile.Close()

	config := readGlobalProcessComposeJSON(configFile)

	project, ok := config.Instances[projectDir]
	if !ok {
		return 0, usererr.WithUserMessage(fmt.Errorf("failed to find projectDir %s in config.Instances", projectDir), "process-compose is not running or it's config is missing. To start it, run `devbox services up`")
	}

	return project.Port, nil
}

func lockFile(file *os.File) error {
	return lockFileWithTimeout(file, fileLockTimeout)
}

// lockFileWithTimeout takes an exclusive flock on file, retrying a
// non-blocking attempt until timeout. It never leaves a blocking flock call
// behind: a blocked call would outlive the timeout, leak its goroutine and
// could take the lock on a file descriptor that has since been closed and
// reused. On error the file is closed.
func lockFileWithTimeout(file *os.File, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			file.Close()
			return fmt.Errorf("failed to lock file: %w", err)
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			file.Close()
			return fmt.Errorf("process-compose file lock timed out after %d seconds", timeout/time.Second)
		}
		time.Sleep(min(fileLockRetryInterval, remaining))
	}
}
