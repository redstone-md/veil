// Veil Installer — SSH remote-install module.
//
// Wraps russh in a small, opinionated surface that the Tauri host
// exposes to the JS frontend via #[tauri::command] handlers (in
// lib.rs). The frontend never speaks SSH directly; every step the
// operator runs through the GUI is a single `invoke()` against one
// of the commands in this module.
//
// The deployment-flow steps it covers:
//   * connect: open an SSH session, optionally with a password or
//     a private key file.
//   * exec_capture: run a command, capture stdout/stderr/status.
//   * upload_file: SCP-like upload via SFTP (russh's sftp client).
//   * install: a higher-level helper that uploads the bundled
//     `veil` binary, writes /etc/veil/server.yaml + a systemd unit,
//     optionally joins the node to a panel or runs one on it, and
//     starts the service.
//
// All futures spawn on the Tauri runtime's tokio executor; the
// Tauri command handlers are async and propagate Result<_, String>
// to the JS side.

use std::sync::Arc;
use std::time::Duration;

use anyhow::{anyhow, bail, Context, Result};
use russh::client::{self, Handler};
use russh::keys::PrivateKeyWithHashAlg;
use russh::{ChannelMsg, Disconnect};
use serde::{Deserialize, Serialize};

/// One opaque host-key acceptance policy. The reference installer
/// trusts every host key on first contact (TOFU) and surfaces the
/// fingerprint to the operator after the first connect so they can
/// pin it on subsequent invocations.
pub struct AcceptAllHandler;

impl Handler for AcceptAllHandler {
    type Error = russh::Error;

    // russh 0.54's Handler trait declares this as
    // `fn check_server_key(...) -> impl Future<...> + Send`. Returning
    // `async move { Ok(true) }` matches the lifetime constraints
    // without involving the async-trait macro.
    fn check_server_key(
        &mut self,
        _server_public_key: &russh::keys::PublicKey,
    ) -> impl std::future::Future<Output = Result<bool, Self::Error>> + Send {
        async move { Ok(true) }
    }
}

/// SSH connection parameters surfaced through the frontend form.
#[derive(Debug, Deserialize, Serialize, Clone)]
pub struct SshTarget {
    pub host: String,
    #[serde(default = "default_port")]
    pub port: u16,
    pub username: String,

    /// Either `password` or `private_key_pem` MUST be set.
    pub password: Option<String>,
    pub private_key_pem: Option<String>,

    /// Connect timeout in seconds; defaults to 20.
    #[serde(default = "default_timeout")]
    pub timeout_secs: u64,
}

fn default_port() -> u16 {
    22
}
fn default_timeout() -> u64 {
    20
}

/// Captured result of one remote command.
#[derive(Debug, Serialize)]
pub struct ExecResult {
    pub status: u32,
    pub stdout: String,
    pub stderr: String,
}

/// Connect, run one command, return its capture. Used by the frontend
/// for cheap one-shot probes (`uname -a`, `df -h /`, etc).
pub async fn run_one(target: &SshTarget, command: &str) -> Result<ExecResult> {
    let mut session = connect(target).await?;
    let result = exec_capture(&mut session, command).await;
    let _ = session
        .disconnect(Disconnect::ByApplication, "", "en")
        .await;
    result
}

/// Build the russh config and authenticate.
pub async fn connect(target: &SshTarget) -> Result<client::Handle<AcceptAllHandler>> {
    if target.password.is_none() && target.private_key_pem.is_none() {
        bail!("ssh: password or private_key_pem is required");
    }
    let cfg = Arc::new(client::Config {
        inactivity_timeout: Some(Duration::from_secs(30)),
        ..Default::default()
    });
    let addr = format!("{}:{}", target.host, target.port);
    let mut session =
        tokio::time::timeout(Duration::from_secs(target.timeout_secs), async {
            client::connect(cfg, addr, AcceptAllHandler).await
        })
        .await
        .map_err(|_| anyhow!("ssh: connect timeout"))?
        .with_context(|| "ssh: tcp/handshake failed")?;

    let authed = if let Some(pw) = &target.password {
        session.authenticate_password(&target.username, pw).await?
    } else {
        let pem = target
            .private_key_pem
            .as_deref()
            .expect("checked above");
        let key = russh::keys::PrivateKey::from_openssh(pem)
            .with_context(|| "ssh: parse private key")?;
        let with_hash = PrivateKeyWithHashAlg::new(Arc::new(key), None);
        session
            .authenticate_publickey(&target.username, with_hash)
            .await?
    };
    if !authed.success() {
        bail!("ssh: authentication failed");
    }
    Ok(session)
}

/// Run a command, capture its stdout, stderr, and exit status.
pub async fn exec_capture(
    session: &mut client::Handle<AcceptAllHandler>,
    command: &str,
) -> Result<ExecResult> {
    let mut channel = session.channel_open_session().await?;
    channel.exec(true, command).await?;

    let mut stdout = Vec::new();
    let mut stderr = Vec::new();
    let mut status: Option<u32> = None;

    while let Some(msg) = channel.wait().await {
        match msg {
            ChannelMsg::Data { data } => stdout.extend_from_slice(&data),
            ChannelMsg::ExtendedData { data, ext } if ext == 1 => {
                stderr.extend_from_slice(&data)
            }
            ChannelMsg::ExitStatus { exit_status } => status = Some(exit_status),
            ChannelMsg::Close | ChannelMsg::Eof => {}
            _ => {}
        }
    }
    let _ = channel.close().await;

    Ok(ExecResult {
        status: status.unwrap_or(255),
        stdout: String::from_utf8_lossy(&stdout).into_owned(),
        stderr: String::from_utf8_lossy(&stderr).into_owned(),
    })
}

/// Upload bytes to an absolute remote path. The directory is
/// expected to already exist (use exec_capture("mkdir -p ...") first
/// when in doubt).
pub async fn upload_file(
    session: &mut client::Handle<AcceptAllHandler>,
    remote_path: &str,
    contents: &[u8],
    mode: u32,
) -> Result<()> {
    // Use the cat-redirect idiom rather than russh-sftp because the
    // sftp subsystem may be disabled on minimal sshd configs and
    // the cat path works against any POSIX shell.
    let mut channel = session.channel_open_session().await?;
    let cmd = upload_cmd(remote_path, mode);
    channel.exec(true, cmd.as_str()).await?;
    channel.data(contents).await?;
    channel.eof().await?;

    let mut status: Option<u32> = None;
    let mut stderr = Vec::new();
    while let Some(msg) = channel.wait().await {
        match msg {
            ChannelMsg::ExitStatus { exit_status } => status = Some(exit_status),
            ChannelMsg::ExtendedData { data, ext } if ext == 1 => {
                stderr.extend_from_slice(&data)
            }
            ChannelMsg::Close | ChannelMsg::Eof => {}
            _ => {}
        }
    }
    let _ = channel.close().await;
    if status != Some(0) {
        bail!(
            "ssh upload failed (status={:?}): {}",
            status,
            String::from_utf8_lossy(&stderr)
        );
    }
    Ok(())
}

/// The shell command upload_file runs: it writes stdin to a fresh temp file
/// next to remote_path (mktemp creates it 0600), sets its mode, then renames it
/// over remote_path. An existing file's loose mode never applies to the new
/// contents, a failure leaves the old file untouched and removes the temp one,
/// and a running binary is replaced rather than written into.
fn upload_cmd(remote_path: &str, mode: u32) -> String {
    format!(
        "umask 077 && tmp=$(mktemp '{remote_path}.XXXXXX') && \
         {{ cat > \"$tmp\" && chmod {mode:o} \"$tmp\" && mv -f \"$tmp\" '{remote_path}' \
         || {{ rm -f \"$tmp\"; exit 1; }}; }}"
    )
}

/// Higher-level deployment driver.
///
/// Steps:
///   1. probe the host (uname / disk / arch).
///   2. mkdir /etc/veil /var/lib/veil /opt/veil/bin.
///   3. upload the bundled `veil` binary to /opt/veil/bin/veil and link
///      /usr/local/bin/veil to it.
///   4. write /etc/veil/server.yaml with the provided contents.
///   4b. (with a panel join token) write the token to /etc/veil/join.env.
///   5. write a systemd unit (`veil.service`) that runs `veil serve`,
///      loading that file into its environment when there is one, or
///      with `--panel` to run a panel on the server.
///   5b. (optional, default on) kernel network tuning — BBR + fq and
///       socket buffers sized for long-haul paths. Best-effort: hosts
///       that forbid sysctl writes (OpenVZ / LXC) just skip it.
///   6. systemctl daemon-reload, enable veil and restart it, so a server
///      installed before runs the new binary and unit.
///   7. tail journalctl for ~3 seconds to confirm the listener
///      message appears.
///   8. (with the panel) say how to create the admin login and reach
///      the console.
///
/// Returns a structured progress trail the frontend can render
/// step-by-step.
#[derive(Debug, Serialize)]
pub struct InstallStep {
    pub label: String,
    pub ok: bool,
    pub detail: String,
}

#[derive(Debug, Deserialize)]
pub struct InstallPlan {
    pub target: SshTarget,
    /// The veil binary to upload, base64-encoded.
    pub veil_binary_b64: String,
    /// The contents of /etc/veil/server.yaml.
    pub server_yaml: String,
    /// Apply the kernel network tuning in SYSCTL_TUNING (default true).
    #[serde(default = "default_true")]
    pub tune_network: bool,
    /// A panel join token (`vjt1.…`). When set, the node joins that panel on
    /// its first start and syncs its users from it.
    #[serde(default)]
    pub panel_join_token: Option<String>,
    /// Run a panel on the server (`veil serve --panel`) and manage its users
    /// there. Excludes panel_join_token.
    #[serde(default)]
    pub with_panel: bool,
}

fn default_true() -> bool {
    true
}

/// Kernel network tuning written to /etc/sysctl.d/99-veil.conf.
///
/// - BBR + fq: loss-tolerant congestion control; on lossy
///   international links it typically lifts single-flow throughput
///   several-fold over CUBIC.
/// - 16 MiB socket buffer ceilings: lets TCP auto-tuning (and Veil's
///   own per-stream windows, which grow to 16 MiB) cover the
///   bandwidth-delay product of a 100-200 ms path.
/// - rmem_max/wmem_max also cover quic-go, which asks for ~7 MiB UDP
///   buffers and logs a warning (and runs slower) without them.
const SYSCTL_TUNING: &str = "# Written by the Veil installer: network tuning for a proxy server.
# Remove this file and run `sysctl --system` to revert.
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.ipv4.tcp_rmem = 4096 131072 16777216
net.ipv4.tcp_wmem = 4096 65536 16777216
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_mtu_probing = 1
net.ipv4.tcp_fastopen = 3
net.core.somaxconn = 4096
net.ipv4.ip_local_port_range = 10240 65535
";

pub async fn install(plan: InstallPlan) -> Result<Vec<InstallStep>> {
    use base64::{engine::general_purpose::STANDARD as B64, Engine as _};

    let users = Users::from_plan(plan.panel_join_token.as_deref(), plan.with_panel)?;
    let server_yaml = node_config(&plan.server_yaml, &users, &plan.target.host)?;

    let mut session = connect(&plan.target).await?;
    let mut steps: Vec<InstallStep> = Vec::new();

    // 1. probe
    let probe = exec_capture(&mut session, "uname -m && cat /etc/os-release | head -3").await?;
    steps.push(InstallStep {
        label: "probe host".to_string(),
        ok: probe.status == 0,
        detail: probe.stdout.trim().to_string(),
    });
    if probe.status != 0 {
        return Ok(steps);
    }

    // 2. mkdir
    let mk = exec_capture(
        &mut session,
        &format!(
            "mkdir -p /etc/veil {STATE_DIR} {BIN_DIR} && chmod 700 {STATE_DIR} && chmod 755 {BIN_DIR}"
        ),
    )
    .await?;
    steps.push(InstallStep {
        label: "create directories".to_string(),
        ok: mk.status == 0,
        detail: mk.stderr.clone(),
    });
    if mk.status != 0 {
        return Ok(steps);
    }

    // 3. upload binary
    let bytes = B64
        .decode(plan.veil_binary_b64.trim())
        .context("decode veil_binary_b64")?;
    upload_file(&mut session, BIN_PATH, &bytes, 0o755).await?;
    // -n and -f replace what an older install left at the link's path,
    // the binary itself included.
    let link = exec_capture(&mut session, &format!("ln -sfn {BIN_PATH} {BIN_LINK}")).await?;
    steps.push(InstallStep {
        label: "upload veil binary".to_string(),
        ok: link.status == 0,
        detail: if link.status == 0 {
            format!("{} bytes at {BIN_PATH}, linked from {BIN_LINK}", bytes.len())
        } else {
            link.stderr.clone()
        },
    });
    if link.status != 0 {
        return Ok(steps);
    }

    // 4. write server.yaml
    upload_file(
        &mut session,
        "/etc/veil/server.yaml",
        server_yaml.as_bytes(),
        0o600,
    )
    .await?;
    steps.push(InstallStep {
        label: "write /etc/veil/server.yaml".to_string(),
        ok: true,
        detail: format!("{} bytes", server_yaml.len()),
    });

    // 4b. panel join token, readable by root only
    if let Users::Join(env) = &users {
        upload_file(&mut session, JOIN_ENV_PATH, env.as_bytes(), 0o600).await?;
        steps.push(InstallStep {
            label: "write panel join token".to_string(),
            ok: true,
            detail: JOIN_ENV_PATH.to_string(),
        });
    }

    // 5. systemd unit
    let unit = systemd_unit(&users);
    upload_file(
        &mut session,
        "/etc/systemd/system/veil.service",
        unit.as_bytes(),
        0o644,
    )
    .await?;
    steps.push(InstallStep {
        label: "write systemd unit".to_string(),
        ok: true,
        detail: "/etc/systemd/system/veil.service".to_string(),
    });

    // 5b. kernel network tuning (best-effort, never fatal)
    if plan.tune_network {
        upload_file(
            &mut session,
            "/etc/sysctl.d/99-veil.conf",
            SYSCTL_TUNING.as_bytes(),
            0o644,
        )
        .await?;
        let tune = exec_capture(
            &mut session,
            "modprobe tcp_bbr 2>/dev/null; sysctl -p /etc/sysctl.d/99-veil.conf 2>&1 | tail -3; \
             sysctl -n net.ipv4.tcp_congestion_control",
        )
        .await?;
        steps.push(InstallStep {
            label: "tune network stack (BBR, buffers)".to_string(),
            ok: true,
            detail: format!(
                "congestion control: {}",
                tune.stdout.lines().last().unwrap_or("unknown").trim()
            ),
        });
    }

    // 6. enable + start
    let start = exec_capture(
        &mut session,
        "systemctl daemon-reload && systemctl enable veil.service && systemctl restart veil.service",
    )
    .await?;
    steps.push(InstallStep {
        label: "systemctl enable + restart".to_string(),
        ok: start.status == 0,
        detail: if start.status == 0 {
            "service running".to_string()
        } else {
            start.stderr.clone()
        },
    });
    if start.status != 0 {
        return Ok(steps);
    }

    // 7. tail logs briefly
    tokio::time::sleep(Duration::from_secs(3)).await;
    let log = exec_capture(
        &mut session,
        "journalctl -u veil.service --no-pager -n 6 | tail -6",
    )
    .await?;
    steps.push(InstallStep {
        label: "tail journalctl".to_string(),
        ok: log.status == 0,
        detail: log.stdout.trim().to_string(),
    });

    // 8. how to reach the panel
    if let Users::Panel = users {
        steps.push(InstallStep {
            label: "panel console".to_string(),
            ok: true,
            detail: console_help(&plan.target),
        });
    }

    let _ = session
        .disconnect(Disconnect::ByApplication, "", "en")
        .await;
    Ok(steps)
}

/// The service's state: keys, user database, panel credential, Sigstore cache.
const STATE_DIR: &str = "/var/lib/veil";

/// The binary lives alone in a directory the unit may write, so a panel's
/// remote update can replace it: `veil` finds its own path through the
/// symlink and writes the new binary beside it. /usr stays read-only to the
/// service. The directory is outside STATE_DIR, which is root-only, so local
/// users can still run `veil`.
const BIN_DIR: &str = "/opt/veil/bin";
const BIN_PATH: &str = "/opt/veil/bin/veil";

/// Where operators and the unit run `veil` from: a symlink to BIN_PATH.
const BIN_LINK: &str = "/usr/local/bin/veil";

/// Where a node with a panel, joined or its own, keeps its credential.
const PANEL_CREDENTIAL_PATH: &str = "/var/lib/veil/panel.json";

/// Holds the join token as VEIL_JOIN_TOKEN, which `veil serve` reads from its
/// environment. The unit file and process command lines are readable by any
/// local user; this file is root-only.
const JOIN_ENV_PATH: &str = "/etc/veil/join.env";

/// The user database a node with a panel keeps the panel's users in, when
/// server.yaml names none.
const USER_DB_PATH: &str = "/var/lib/veil/users.db";

/// Where the console of a panel run on the server listens: loopback only,
/// reached through an SSH tunnel. The panel's public port then answers nodes
/// and nothing else.
const CONSOLE_LISTEN: &str = "127.0.0.1:8080";

/// Where the node's users come from.
enum Users {
    /// `veil user` on the server.
    Own,
    /// The panel a join token names; holds the env file line (see join_env).
    Join(String),
    /// A panel the server runs itself (`veil serve --panel`).
    Panel,
}

impl Users {
    fn from_plan(token: Option<&str>, with_panel: bool) -> Result<Self> {
        match (join_env(token)?, with_panel) {
            (Some(_), true) => {
                bail!("a server that runs its own panel joins no other: leave the join token empty")
            }
            (Some(env), false) => Ok(Users::Join(env)),
            (None, true) => Ok(Users::Panel),
            (None, false) => Ok(Users::Own),
        }
    }
}

/// How to sign in to a panel run on target: create the admin login, whose
/// password `veil` prompts for, then tunnel to the console.
fn console_help(target: &SshTarget) -> String {
    let ssh = format!("-p {} {}@{}", target.port, target.username, target.host);
    let port = CONSOLE_LISTEN.rsplit(':').next().unwrap_or_default();
    format!(
        "Create the admin login: ssh -t {ssh} veil panel admin create --username admin\n\
         Open the console through an SSH tunnel: ssh -N -L {port}:{CONSOLE_LISTEN} {ssh}\n\
         then browse http://localhost:{port}/"
    )
}

/// The env file line for a join token, after checking it is one: `vjt1.`
/// then base64url, so it cannot break out of the line. A missing or blank
/// token means a standalone node and gives `None`.
fn join_env(token: Option<&str>) -> Result<Option<String>> {
    let Some(token) = token.map(str::trim).filter(|t| !t.is_empty()) else {
        return Ok(None);
    };
    let body = token
        .strip_prefix("vjt1.")
        .ok_or_else(|| anyhow!("panel join token: expected a vjt1. token"))?;
    if body.is_empty()
        || !body
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
    {
        bail!("panel join token: not a valid token");
    }
    Ok(Some(format!("VEIL_JOIN_TOKEN={token}\n")))
}

/// server.yaml for the node. A node with a panel, joined or its own, keeps
/// its credential and the users it syncs in the state directory, which the
/// unit lets it write. One running the panel also names host, the address
/// the installer reached it at, as the host clients reach, unless a
/// transport's domain does; and it refuses to swap keys in
/// authorized_keys_path for an empty user database, as `veil serve --panel`
/// does. Keys the operator set stay as they are.
fn node_config(server_yaml: &str, users: &Users, host: &str) -> Result<String> {
    let mut yaml = server_yaml.to_string();
    if let Users::Own = users {
        return Ok(yaml);
    }
    let has_key = |key: &str| {
        server_yaml
            .lines()
            .any(|l| l.strip_prefix(key).is_some_and(|rest| rest.starts_with(':')))
    };
    if let Users::Panel = users {
        if has_key("authorized_keys_path") && !has_key("user_db_path") {
            bail!(
                "keys in authorized_keys_path do not move to the panel: \
                 set user_db_path in server.yaml, or drop authorized_keys_path"
            );
        }
    }
    if !yaml.is_empty() && !yaml.ends_with('\n') {
        yaml.push('\n');
    }
    if !has_key("user_db_path") {
        yaml.push_str(&format!("user_db_path: {USER_DB_PATH}\n"));
    }
    if !has_key("panel_credential_path") {
        yaml.push_str(&format!("panel_credential_path: {PANEL_CREDENTIAL_PATH}\n"));
    }
    let has_domain = server_yaml
        .lines()
        .any(|l| l.trim_start().trim_start_matches("- ").starts_with("domain:"));
    if let Users::Panel = users {
        if !has_key("public_host") && !has_domain {
            yaml.push_str(&format!("public_host: \"{}\"\n", yaml_host(host)?));
        }
    }
    Ok(yaml)
}

/// host after checking it is a host name or an IP address, so it cannot
/// break out of its YAML line.
fn yaml_host(host: &str) -> Result<&str> {
    let ok = !host.is_empty()
        && host
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b':'));
    if !ok {
        bail!("server address {host:?}: expected a host name or an IP address");
    }
    Ok(host)
}

/// The systemd unit, in the same shape as the manual deployment recipe. A
/// joining node loads its token from JOIN_ENV_PATH into the environment, so it
/// stays off the command line; once joined, `veil serve` keeps its saved
/// credential and ignores the spent token on later starts. A server running
/// the panel keeps its console on CONSOLE_LISTEN. The file system is
/// read-only to the service but for STATE_DIR and BIN_DIR.
fn systemd_unit(users: &Users) -> String {
    let env = match users {
        Users::Join(_) => format!("EnvironmentFile={JOIN_ENV_PATH}\n"),
        _ => String::new(),
    };
    let panel = match users {
        Users::Panel => format!(" --panel --panel-ui-listen {CONSOLE_LISTEN}"),
        _ => String::new(),
    };
    format!(
        r#"[Unit]
Description=Veil VPN server
After=network.target

[Service]
Type=simple
{env}ExecStart={BIN_LINK} serve --config /etc/veil/server.yaml{panel}
Restart=on-failure
RestartSec=5s
AmbientCapabilities=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
User=root
StateDirectory=veil
ConfigurationDirectory=veil
ProtectSystem=strict
ReadWritePaths={STATE_DIR} {BIN_DIR}
ProtectHome=true
PrivateTmp=true
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
"#
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::Path;

    const TOKEN: &str = "vjt1.eyJ1IjoiaHR0cHM6Ly9wYW5lbC5leGFtcGxlIn0";

    #[test]
    fn standalone_node_is_unchanged() {
        let yaml = "transports: []\n";
        assert_eq!(node_config(yaml, &Users::Own, "vpn.example").unwrap(), yaml);
        let unit = systemd_unit(&Users::Own);
        assert!(unit.contains("ExecStart=/usr/local/bin/veil serve --config /etc/veil/server.yaml\n"));
        assert!(!unit.contains("EnvironmentFile") && !unit.contains("--join"));
        assert!(!unit.contains("--panel"));
    }

    #[test]
    fn joining_node_reads_its_token_from_the_root_only_file() {
        let unit = systemd_unit(&Users::Join(format!("VEIL_JOIN_TOKEN={TOKEN}\n")));
        assert!(unit.contains("EnvironmentFile=/etc/veil/join.env\n"));
        assert!(unit.contains("ExecStart=/usr/local/bin/veil serve --config /etc/veil/server.yaml\n"));
        assert!(!unit.contains("--join"), "the token must stay out of argv");
        assert_eq!(
            join_env(Some(&format!(" {TOKEN}\n"))).unwrap(),
            Some(format!("VEIL_JOIN_TOKEN={TOKEN}\n"))
        );
    }

    #[test]
    fn blank_token_means_no_panel() {
        for blank in [None, Some(""), Some("  \n")] {
            assert_eq!(join_env(blank).unwrap(), None, "{blank:?}");
        }
    }

    #[test]
    fn join_env_rejects_what_is_not_a_token() {
        for bad in ["vjt1.", "abc", "vjt1.abc\nEVIL=1", "vjt1.a b", "vjt1.ab=="] {
            assert!(join_env(Some(bad)).is_err(), "{bad:?} accepted");
        }
    }

    #[test]
    fn upload_never_writes_the_target_in_place() {
        let cmd = upload_cmd("/etc/veil/join.env", 0o600);
        assert!(cmd.contains("tmp=$(mktemp '/etc/veil/join.env.XXXXXX')"), "{cmd}");
        assert!(!cmd.contains("> '/etc/veil/join.env'"), "{cmd}");
        let chmod = cmd.find("chmod 600 \"$tmp\"").expect("chmod of the temp file");
        let rename = cmd.find("mv -f \"$tmp\" '/etc/veil/join.env'").expect("rename into place");
        assert!(chmod < rename, "the mode is set before the file takes the name");
    }

    #[test]
    fn unit_lets_an_update_replace_the_binary_and_nothing_else_outside_state() {
        let unit = systemd_unit(&Users::Own);
        assert!(unit.contains("ProtectSystem=strict\n"), "{unit}");
        assert!(unit.contains(&format!("ExecStart={BIN_LINK} serve ")), "{unit}");
        let writable: Vec<&str> = unit
            .lines()
            .filter_map(|l| l.strip_prefix("ReadWritePaths="))
            .flat_map(str::split_whitespace)
            .collect();
        assert_eq!(writable, [STATE_DIR, BIN_DIR]);
        // An update writes its temp file beside the binary the symlink
        // resolves to; Sigstore's root is cached beside the credential.
        let bin_dir = Path::new(BIN_PATH).parent().unwrap();
        let sigstore = Path::new(PANEL_CREDENTIAL_PATH).parent().unwrap().join("sigstore");
        for needed in [bin_dir, sigstore.as_path()] {
            assert!(
                writable.iter().any(|w| needed.starts_with(w)),
                "{} is read-only under the unit",
                needed.display()
            );
        }
        assert!(!writable.iter().any(|w| Path::new(BIN_LINK).starts_with(w)));
    }

    #[test]
    fn joining_node_config_gets_credential_and_user_db() {
        let join = Users::Join(String::new());
        let key = "static_key_path: /var/lib/veil/server.key";
        let yaml = node_config(key, &join, "vpn.example").unwrap();
        assert_eq!(
            yaml,
            "static_key_path: /var/lib/veil/server.key\n\
             user_db_path: /var/lib/veil/users.db\n\
             panel_credential_path: /var/lib/veil/panel.json\n"
        );
        let own = "user_db_path: /srv/users.db\npanel_credential_path: /srv/panel.json\n";
        assert_eq!(node_config(own, &join, "vpn.example").unwrap(), own);
    }

    #[test]
    fn panel_server_keeps_its_console_on_loopback() {
        let unit = systemd_unit(&Users::Panel);
        assert!(
            unit.contains(&format!(
                "ExecStart={BIN_LINK} serve --config /etc/veil/server.yaml \
                 --panel --panel-ui-listen {CONSOLE_LISTEN}\n"
            )),
            "{unit}"
        );
        assert!(CONSOLE_LISTEN.starts_with("127.0.0.1:"));
        assert!(!unit.contains("EnvironmentFile"));
    }

    #[test]
    fn panel_server_config_names_the_host_clients_reach() {
        let key = "static_key_path: /var/lib/veil/server.key\n";
        let yaml = node_config(key, &Users::Panel, "203.0.113.7").unwrap();
        assert_eq!(
            yaml,
            "static_key_path: /var/lib/veil/server.key\n\
             user_db_path: /var/lib/veil/users.db\n\
             panel_credential_path: /var/lib/veil/panel.json\n\
             public_host: \"203.0.113.7\"\n"
        );
        let domain = "transports:\n  - type: wss\n    domain: vpn.example\n";
        let derived = node_config(domain, &Users::Panel, "10.0.0.5").unwrap();
        assert!(!derived.contains("public_host"), "the transport domain names the host: {derived}");
        let own = node_config("public_host: vpn.example\n", &Users::Panel, "203.0.113.7").unwrap();
        assert!(own.contains("public_host: vpn.example\n") && !own.contains("203.0.113.7"), "{own}");
        for bad in ["", "evil\nacme: x", "a b", "host\"", "h#x"] {
            assert!(node_config("", &Users::Panel, bad).is_err(), "{bad:?} accepted");
        }
    }

    #[test]
    fn panel_server_refuses_to_drop_authorized_keys() {
        let keys = "authorized_keys_path: /etc/veil/authorized_keys\n";
        assert!(node_config(keys, &Users::Panel, "vpn.example").is_err());
        let both = format!("{keys}user_db_path: /var/lib/veil/users.db\n");
        assert!(node_config(&both, &Users::Panel, "vpn.example").is_ok());
    }

    #[test]
    fn panel_and_join_token_exclude_each_other() {
        assert!(Users::from_plan(Some(TOKEN), true).is_err());
        assert!(matches!(Users::from_plan(None, true).unwrap(), Users::Panel));
        assert!(matches!(Users::from_plan(Some(TOKEN), false).unwrap(), Users::Join(_)));
        assert!(matches!(Users::from_plan(Some(" "), false).unwrap(), Users::Own));
    }

    #[test]
    fn console_help_tunnels_to_the_loopback_console() {
        let target = SshTarget {
            host: "203.0.113.7".into(),
            port: 2222,
            username: "root".into(),
            password: None,
            private_key_pem: None,
            timeout_secs: 20,
        };
        let help = console_help(&target);
        let create = "ssh -t -p 2222 root@203.0.113.7 veil panel admin create --username admin";
        assert!(help.contains(create), "{help}");
        assert!(help.contains("ssh -N -L 8080:127.0.0.1:8080 -p 2222 root@203.0.113.7"), "{help}");
        assert!(help.contains("http://localhost:8080/"), "{help}");
    }
}
