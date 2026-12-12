"""Install the exact packaged engine on a disposable Windows VM without starting it."""
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time


def exchange(core, action):
    core.stdin.write(json.dumps({"action": action}) + "\n")
    core.stdin.flush()
    reply = json.loads(core.stdout.readline())
    if reply.get("error"):
        raise RuntimeError(f"Core rejected {action}")
    return reply


def exercise(path, env, first_launch):
    with subprocess.Popen([str(path)], cwd=path.parent, env=env, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, encoding="utf-8",
                          creationflags=subprocess.CREATE_NO_WINDOW) as core:
        try:
            state = exchange(core, "state")["state"]
            if not state["supported"] or state["ready"] == first_launch:
                raise RuntimeError("Expected a clean first launch and a verified engine on restart")
            if first_launch:
                state = exchange(core, "install")["state"]
                deadline = time.monotonic() + 30
                while state["busy"]:
                    if time.monotonic() > deadline:
                        raise TimeoutError("Offline installation did not finish")
                    time.sleep(.1)
                    state = exchange(core, "state")["state"]
            if state["error"] or not state["ready"] or state["active"] or state["dns"]:
                raise RuntimeError("Expected a verified offline installation without an active profile or DNS")
            reply = exchange(core, "quit")
            if not reply.get("quit") or core.wait(timeout=15) != 0:
                raise RuntimeError("Core did not close normally")
        finally:
            if core.poll() is None:
                core.kill()


def main():
    if (os.name != "nt" or os.getenv("GITHUB_ACTIONS") != "true" or
            os.getenv("RUNNER_ENVIRONMENT") != "github-hosted" or os.getenv("GITHUB_EVENT_NAME") != "push"):
        raise RuntimeError("Only use a disposable GitHub-hosted Windows runner on push")
    with tempfile.TemporaryDirectory(dir=os.environ["RUNNER_TEMP"]) as folder, socket.socket() as blocked:
        # Keep HTTP(S) downloads unavailable to this child, without changing
        # firewall policy or any global proxy setting on the runner.
        blocked.bind(("127.0.0.1", 0))
        url = f"http://127.0.0.1:{blocked.getsockname()[1]}"
        env = dict(os.environ, HTTPS_PROXY=url, HTTP_PROXY=url, NO_PROXY="")
        path = Path(folder) / "app" / "Volna.Core.exe"
        path.parent.mkdir()
        shutil.copyfile("dist/app/Volna.Core.exe", path)
        # A stale user download left by a previous version cannot override
        # the release payload. A network-only build would fail this test.
        (Path(folder) / "zapret2-v1.0.8.zip").write_bytes(b"invalid archive")
        exercise(path, env, True)
        exercise(path, env, False)
    print("Verified offline installation and restart from the packaged core. No profile or DNS started.")


if __name__ == "__main__":
    main()
