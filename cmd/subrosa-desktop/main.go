package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"subrosa/internal/launcher"
)

func main() {
	os.Exit(run())
}

func run() int {
	rawAddr := os.Getenv("SUBROSA_ADDR")
	ep, err := launcher.ResolveEndpoint(rawAddr)
	if err != nil {
		launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("无效的服务地址配置 SUBROSA_ADDR：%v", err))
		return 1
	}

	// Verify a Chromium-family browser is available BEFORE spawning subrosa.exe
	// so missing-browser environments exit cleanly without leaving an orphan relay process.
	browserPath, ok := launcher.FindChromiumBrowser(launcher.DefaultBrowserCandidates(), os.Stat)
	if !ok {
		launcher.ShowErrorDialog(
			"Subrosa",
			"未检测到 Microsoft Edge、Google Chrome 或 Brave，无法启动隔离纯净窗口。\n\n你仍可直接运行 subrosa.exe 并在浏览器访问 "+ep.AppURL+"。",
		)
		return 1
	}

	stateDir := filepath.Join(os.TempDir(), "subrosa-desktop", "port-"+ep.Port)
	sessions := launcher.NewSessionManager(stateDir, launcher.IsPIDAlive)

	lockPath, err := sessions.AcquireWindowLock(os.Getpid())
	if err != nil {
		launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("初始化本地会话目录失败：%v", err))
		return 1
	}
	defer func() {
		_ = sessions.ReleaseWindowLock(lockPath)
		if serverPID, stop, cErr := sessions.ClaimManagedServerShutdown(); cErr == nil && stop {
			_ = launcher.TerminatePID(serverPID)
		}
	}()

	httpClient := &http.Client{Timeout: 350 * time.Millisecond}
	probeCtx, probeCancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	alreadyHealthy := launcher.CheckHealth(probeCtx, httpClient, ep.HealthURL)
	probeCancel()

	if !alreadyHealthy {
		serverExe, sErr := resolveSiblingServerExe()
		if sErr != nil {
			launcher.ShowErrorDialog("Subrosa", sErr.Error())
			return 1
		}

		var extraEnv []string
		if strings.TrimSpace(rawAddr) == "" {
			extraEnv = append(extraEnv, "SUBROSA_ADDR="+ep.ChildEnvAddr)
		}

		serverPID, startErr := launcher.StartHiddenServer(serverExe, extraEnv)
		if startErr != nil {
			launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("启动本地中继服务失败：%v", startErr))
			return 1
		}
		if rErr := sessions.RecordManagedServer(serverPID); rErr != nil {
			_ = launcher.TerminatePID(serverPID)
			launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("记录本地服务状态失败：%v", rErr))
			return 1
		}

		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		waitErr := launcher.WaitForHealth(waitCtx, httpClient, ep.HealthURL, 50*time.Millisecond)
		waitCancel()
		if waitErr != nil {
			_ = launcher.TerminatePID(serverPID)
			launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("本地服务未能在 5 秒内就绪（%s）：%v", ep.AppURL, waitErr))
			return 1
		}
	}

	profileDir, err := sessions.CreateTempProfile()
	if err != nil {
		launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("创建临时隔离窗口配置失败：%v", err))
		return 1
	}
	defer launcher.RemoveTempProfile(profileDir)

	args := []string{
		"--app=" + ep.AppURL,
		"--user-data-dir=" + profileDir,
		"--window-size=860,720",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=msEdgeSidebarV2",
	}

	browserCmd := exec.Command(browserPath, args...)
	if err := browserCmd.Run(); err != nil {
		// Non-zero exit codes can occur on user force-close; only surface startup errors if the process never started.
		if browserCmd.Process == nil {
			launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("启动独立窗口失败：%v", err))
			return 1
		}
	}
	return 0
}

func resolveSiblingServerExe() (string, error) {
	selfExe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位当前启动器路径：%w", err)
	}
	dir := filepath.Dir(selfExe)
	name := "subrosa"
	if runtime.GOOS == "windows" {
		name = "subrosa.exe"
	}
	candidate := filepath.Join(dir, name)
	if info, sErr := os.Stat(candidate); sErr != nil || info.IsDir() {
		return "", fmt.Errorf("未在同目录找到 %s，请先运行 .\\scripts\\build.ps1 构建程序。", name)
	}
	return candidate, nil
}
