package media

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestLinuxBackgroundProcessPriorities(t *testing.T) {
	for _, tool := range []string{"nice", "ionice"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	priority := BackgroundCommand(t.Context(), "nice")
	if priority.SysProcAttr.Pdeathsig != syscall.SIGKILL {
		t.Fatal("helper can outlive the service")
	}
	output, err := priority.Output()
	nice, parseErr := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil || parseErr != nil || nice < 10 {
		t.Fatalf("background CPU priority: %q %v", output, err)
	}
	output, err = BackgroundCommand(t.Context(), "ionice").Output()
	if err != nil || !strings.Contains(string(output), "idle") {
		t.Fatalf("background I/O priority: %q %v", output, err)
	}
}
