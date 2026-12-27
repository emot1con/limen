#!/usr/bin/env python3
"""Create (not start) a copy of an existing container that runs a different image.

Everything that makes the existing deployment work is read from `docker inspect` of the
source container and re-applied: environment, mounts, networks (with aliases), published
ports, restart policy, resource limits, log config, labels, user and so on. The source
container is never modified. Prints the new container id on stdout; nothing else goes to
stdout. Secrets (environment values) are passed through a 0600 temp file, never on the
command line and never logged.

Stdlib only, so it runs on a stock Ubuntu 22.04 VPS.

    clone_container.py --source app --image ghcr.io/o/r:<sha> --name app [--no-publish]
                       [--label k=v ...]
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile


def docker(*args, check=True):
    p = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and p.returncode != 0:
        sys.exit("docker %s failed: %s" % (args[0], p.stderr.strip()))
    return p


def inspect(kind, ref):
    out = docker(kind, "inspect", ref).stdout
    return json.loads(out)[0]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--source", required=True)
    ap.add_argument("--image", required=True)
    ap.add_argument("--name", required=True)
    ap.add_argument("--no-publish", action="store_true", help="do not publish ports (candidate)")
    ap.add_argument("--label", action="append", default=[])
    ap.add_argument("--env-override", help="file with KEY=VALUE lines that replace/add variables (comments with #)")
    ap.add_argument("--restart", help="restart policy to use instead of the source's (name[:max])")
    a = ap.parse_args()

    src = inspect("container", a.source)
    old_img = inspect("image", src["Image"])
    cfg, host = src["Config"], src["HostConfig"]
    img_cfg = old_img.get("Config") or {}

    # Entrypoint/Cmd overrides cannot be replayed safely: refuse instead of changing behaviour.
    for key in ("Entrypoint", "Cmd"):
        if (cfg.get(key) or None) != (img_cfg.get(key) or None):
            sys.exit("source container overrides %s; refusing to guess (see docs/CI-CD.md)" % key)

    args = ["create", "--name", a.name]

    # --- environment: only what the container adds on top of its old image ---
    image_env = set(img_cfg.get("Env") or [])
    env = [e for e in (cfg.get("Env") or []) if e not in image_env]
    if a.env_override and os.path.isfile(a.env_override):
        mode = os.stat(a.env_override).st_mode & 0o077
        if mode:
            sys.exit("%s must not be readable by group/others (chmod 600)" % a.env_override)
        index = {e.split("=", 1)[0]: i for i, e in enumerate(env)}
        with open(a.env_override) as f:
            for raw in f:
                line = raw.rstrip("\n")
                if not line.strip() or line.lstrip().startswith("#"):
                    continue
                if not re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", line):
                    sys.exit("invalid line in %s (expected KEY=VALUE)" % a.env_override)
                key = line.split("=", 1)[0]
                if key in index:
                    env[index[key]] = line
                else:
                    index[key] = len(env)
                    env.append(line)
    for e in env:
        if "\n" in e:
            sys.exit("environment value with a newline is not supported")
    tmp = tempfile.mkdtemp(prefix="clone-")
    try:
        os.chmod(tmp, 0o700)
        env_file = os.path.join(tmp, "env")
        fd = os.open(env_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as f:
            f.write("\n".join(env) + ("\n" if env else ""))
        if env:
            args += ["--env-file", env_file]

        # --- labels: user labels of the container (not those of the old image) ---
        image_labels = img_cfg.get("Labels") or {}
        for k, v in sorted((cfg.get("Labels") or {}).items()):
            if image_labels.get(k) == v:
                continue
            args += ["--label", "%s=%s" % (k, v)]
        for l in a.label:
            args += ["--label", l]

        if cfg.get("User") and cfg.get("User") != img_cfg.get("User"):
            args += ["--user", cfg["User"]]
        if cfg.get("WorkingDir") and cfg.get("WorkingDir") != img_cfg.get("WorkingDir"):
            args += ["--workdir", cfg["WorkingDir"]]
        if cfg.get("Hostname") and not src["Id"].startswith(cfg["Hostname"]):
            args += ["--hostname", cfg["Hostname"]]
        if cfg.get("StopSignal") and cfg.get("StopSignal") != img_cfg.get("StopSignal"):
            args += ["--stop-signal", cfg["StopSignal"]]
        if cfg.get("StopTimeout") is not None and cfg.get("StopTimeout") != img_cfg.get("StopTimeout"):
            args += ["--stop-timeout", str(cfg["StopTimeout"])]

        # --- restart policy, logging, resources, security ---
        rp = host.get("RestartPolicy") or {}
        if a.restart:
            args += ["--restart", a.restart]
        elif rp.get("Name"):
            val = rp["Name"]
            if rp["Name"] == "on-failure" and rp.get("MaximumRetryCount"):
                val += ":%d" % rp["MaximumRetryCount"]
            args += ["--restart", val]
        lc = host.get("LogConfig") or {}
        if lc.get("Type") and lc["Type"] != "json-file" or lc.get("Config"):
            args += ["--log-driver", lc.get("Type", "json-file")]
            for k, v in sorted((lc.get("Config") or {}).items()):
                args += ["--log-opt", "%s=%s" % (k, v)]
        for h in host.get("ExtraHosts") or []:
            args += ["--add-host", h]
        for d in host.get("Dns") or []:
            args += ["--dns", d]
        for c in host.get("CapAdd") or []:
            args += ["--cap-add", c]
        for c in host.get("CapDrop") or []:
            args += ["--cap-drop", c]
        for s in host.get("SecurityOpt") or []:
            args += ["--security-opt", s]
        for g in host.get("GroupAdd") or []:
            args += ["--group-add", g]
        if host.get("Privileged"):
            args += ["--privileged"]
        if host.get("ReadonlyRootfs"):
            args += ["--read-only"]
        if host.get("Init"):
            args += ["--init"]
        for path, opts in sorted((host.get("Tmpfs") or {}).items()):
            args += ["--tmpfs", path + (":" + opts if opts else "")]
        if host.get("Memory"):
            args += ["--memory", str(host["Memory"])]
        if host.get("MemoryReservation"):
            args += ["--memory-reservation", str(host["MemoryReservation"])]
        if host.get("NanoCpus"):
            args += ["--cpus", str(host["NanoCpus"] / 1e9)]
        if host.get("PidsLimit"):
            args += ["--pids-limit", str(host["PidsLimit"])]
        for k, v in sorted((host.get("Sysctls") or {}).items()):
            args += ["--sysctl", "%s=%s" % (k, v)]
        for u in host.get("Ulimits") or []:
            args += ["--ulimit", "%s=%d:%d" % (u["Name"], u["Soft"], u["Hard"])]

        # --- mounts (bind + named/anonymous volumes + tmpfs handled above) ---
        for m in src.get("Mounts") or []:
            ro = ",readonly" if not m.get("RW", True) else ""
            if m["Type"] == "bind":
                args += ["--mount", "type=bind,src=%s,dst=%s%s" % (m["Source"], m["Destination"], ro)]
            elif m["Type"] == "volume":
                args += ["--mount", "type=volume,src=%s,dst=%s%s" % (m["Name"], m["Destination"], ro)]

        # --- published ports ---
        if not a.no_publish:
            for cport, binds in sorted((host.get("PortBindings") or {}).items()):
                for b in binds or []:
                    ip = b.get("HostIp") or ""
                    hp = b.get("HostPort") or ""
                    spec = ":".join(x for x in (ip, hp) if x != "") if ip else hp
                    args += ["-p", "%s:%s" % (spec, cport) if spec else cport]

        # --- networks: first one on `create`, the rest connected afterwards ---
        nets = src["NetworkSettings"].get("Networks") or {}
        short_id = src["Id"][:12]

        def aliases(n):
            return [x for x in (nets[n].get("Aliases") or []) if x != short_id and x != a.name]

        mode = host.get("NetworkMode") or "default"
        order = list(nets)
        if mode in nets:
            order.remove(mode)
            order.insert(0, mode)
        if mode in ("host", "none") or mode.startswith("container:"):
            args += ["--network", mode]
            order = []
        elif order:
            args += ["--network", order[0]]
            for al in aliases(order[0]):
                args += ["--network-alias", al]

        args += [a.image]
        created = docker(*args).stdout.strip()
        try:
            for n in order[1:]:
                cmd = ["network", "connect"]
                for al in aliases(n):
                    cmd += ["--alias", al]
                docker(*cmd, n, created)
        except SystemExit:
            docker("rm", "-f", created, check=False)
            raise
        print(created)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    main()
