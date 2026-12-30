package main

import (
	"context"
	"fmt"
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
	sessions := launcher.NewSessionManagerWithIdentity(stateDir, launcher.ProcessIdentity)
	httpClient := launcher.NewLocalHTTPClient(350 * time.Millisecond)

	var lockPath string
	var startupErrMsg string

	// Serialize lock acquisition, health probing, and hidden server spawning across concurrent launches
	// so rapid double-clicks never spawn duplicate servers or overwrite server.pid.
	startCtx, startCancel := context.WithTimeout(context.Background(), 10*time.Second)
	lockErr := launcher.WithStateLock(startCtx, stateDir, ep.Port, func() error {
		lp, aErr := sessions.AcquireWindowLock(os.Getpid())
		if aErr != nil {
			startupErrMsg = fmt.Sprintf("初始化本地会话目录失败：%v", aErr)
			return aErr
		}

		probeCtx, probeCancel := context.WithTimeout(startCtx, 400*time.Millisecond)
		alreadyHealthy := launcher.CheckHealth(probeCtx, httpClient, ep.HealthURL)
		probeCancel()

		if !alreadyHealthy {
			serverExe, sErr := resolveSiblingServerExe()
			if sErr != nil {
				_ = sessions.ReleaseWindowLock(lp)
				startupErrMsg = sErr.Error()
				return sErr
			}

			var extraEnv []string
			if strings.TrimSpace(rawAddr) == "" {
				extraEnv = append(extraEnv, "SUBROSA_ADDR="+ep.ChildEnvAddr)
			}

			serverPID, startErr := launcher.StartHiddenServer(serverExe, extraEnv)
			if startErr != nil {
				_ = sessions.ReleaseWindowLock(lp)
				startupErrMsg = fmt.Sprintf("启动本地中继服务失败：%v", startErr)
				return startErr
			}
			if rErr := sessions.RecordManagedServer(serverPID); rErr != nil {
				_ = launcher.TerminatePID(serverPID)
				sessions.ClearManagedServer()
				_ = sessions.ReleaseWindowLock(lp)
				startupErrMsg = fmt.Sprintf("记录本地服务状态失败：%v", rErr)
				return rErr
			}

			waitCtx, waitCancel := context.WithTimeout(startCtx, 5*time.Second)
			waitErr := launcher.WaitForHealth(waitCtx, httpClient, ep.HealthURL, 50*time.Millisecond)
			waitCancel()
			if waitErr != nil {
				_ = launcher.TerminatePID(serverPID)
				sessions.ClearManagedServer()
				_ = sessions.ReleaseWindowLock(lp)
				startupErrMsg = fmt.Sprintf("本地服务未能在 5 秒内就绪（%s）：%v", ep.AppURL, waitErr)
				return waitErr
			}
		}

		lockPath = lp
		return nil
	})
	startCancel()

	if lockErr != nil {
		if startupErrMsg == "" {
			startupErrMsg = fmt.Sprintf("启动本地服务超时或失败：%v", lockErr)
		}
		launcher.ShowErrorDialog("Subrosa", startupErrMsg)
		return 1
	}

	profileDir, err := sessions.CreateTempProfile()
	if err != nil {
		shutdownSession(stateDir, ep.Port, sessions, lockPath, "")
		launcher.ShowErrorDialog("Subrosa", fmt.Sprintf("创建临时隔离窗口配置失败：%v", err))
		return 1
	}

	defer shutdownSession(stateDir, ep.Port, sessions, lockPath, profileDir)

	args := launcher.BuildBrowserArgs(ep.AppURL, profileDir)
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

func shutdownSession(stateDir, port string, sessions *launcher.SessionManager, lockPath, profileDir string) {
	launcher.RemoveTempProfile(profileDir)
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	_ = launcher.WithStateLock(stopCtx, stateDir, port, func() error {
		_ = sessions.ReleaseWindowLock(lockPath)
		if serverPID, stop, cErr := sessions.ClaimManagedServerShutdown(); cErr == nil && stop {
			_ = launcher.TerminatePID(serverPID)
		}
		sessions.SweepOrphanProfiles()
		return nil
	})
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
