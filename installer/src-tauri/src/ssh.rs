// Veil Installer — SSH remote-install module.
//
// Wraps russh in a small, opinionated surface that the Tauri host
// exposes to the JS frontend via #[tauri::command] handlers (in
// lib.rs). The frontend never speaks SSH directly.
//
//   * host_key / connect: trust on first use. The operator confirms the
//     host key host_key reads; connect accepts only that key, then signs
//     in with a password or a private key.
//   * exec_capture: run a command, capture stdout/stderr/status.
//   * upload_file: write bytes to a remote path through `cat`.
//   * install: the wizard's bring-up. It downloads the release binary
//     for the server's architecture, uploads it, writes
//     /etc/veil/server.yaml and a systemd unit, optionally joins the
//     node to a panel or runs one on it, starts the service and checks
//     it stays up, streaming each step as an InstallEvent.

use std::future::Future;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use anyhow::{anyhow, bail, Context, Result};
use russh::client::{self, Handler};
use russh::keys::{HashAlg, PrivateKeyWithHashAlg, PublicKey};
use russh::{ChannelMsg, Disconnect};
use serde::{Deserialize, Serialize};

use crate::release;
use crate::server_config::{
    self, describe, listeners, public_host, Listener, ServerSettings, USER_DB_PATH,
};

/// A server's host key as the operator compares it: its algorithm and its
/// SHA-256 fingerprint in OpenSSH form (`SHA256:…`, as `ssh-keygen -lf`
/// prints it).
#[derive(Debug, Clone, PartialEq, Serialize)]
pub struct HostKey {
    pub algorithm: String,
    pub fingerprint: String,
}

impl HostKey {
    fn of(key: &PublicKey) -> Self {
        HostKey {
            algorithm: key.algorithm().as_str().to_string(),
            fingerprint: key.fingerprint(HashAlg::Sha256).to_string(),
        }
    }
}

/// Trust on first use: the operator confirms the fingerprint host_key
/// reads, and every later connect accepts only that key. The check records
/// the key the server presented, so a refusal can name it.
pub struct HostKeyCheck {
    /// The confirmed fingerprint. None accepts no key: host_key only reads
    /// it and never gets as far as sending credentials.
    pinned: Option<String>,
    seen: Arc<Mutex<Option<HostKey>>>,
}

impl Handler for HostKeyCheck {
    type Error = russh::Error;

    async fn check_server_key(&mut self, key: &PublicKey) -> Result<bool, Self::Error> {
        let key = HostKey::of(key);
        let trusted = self.pinned.as_deref() == Some(key.fingerprint.as_str());
        *self.seen.lock().unwrap_or_else(PoisonError::into_inner) = Some(key);
        Ok(trusted)
    }
}

/// Open the SSH transport to host:port, accepting only the pinned host key.
/// Also returns the key the server presented, if it got that far.
async fn handshake(
    host: &str,
    port: u16,
    timeout_secs: u64,
    pinned: Option<&str>,
) -> (Result<client::Handle<HostKeyCheck>>, Option<HostKey>) {
    let seen = Arc::new(Mutex::new(None));
    let check = HostKeyCheck {
        pinned: pinned.map(str::to_string),
        seen: seen.clone(),
    };
    let cfg = Arc::new(client::Config {
        inactivity_timeout: Some(Duration::from_secs(30)),
        // Keeps the session up while the install downloads the release.
        keepalive_interval: Some(Duration::from_secs(10)),
        ..Default::default()
    });
    let addr = format!("{host}:{port}");
    let session = tokio::time::timeout(Duration::from_secs(timeout_secs), async {
        client::connect(cfg, addr, check).await
    })
    .await
    .map_err(|_| anyhow!("ssh: connect timeout"))
    .and_then(|r| r.context("ssh: tcp/handshake failed"));
    let seen = seen.lock().unwrap_or_else(PoisonError::into_inner).take();
    (session, seen)
}

/// Read host:port's host key for the operator to confirm. Sends no
/// credentials: the handshake stops at the key.
pub async fn host_key(host: &str, port: u16) -> Result<HostKey> {
    let (session, seen) = handshake(host, port, default_timeout(), None).await;
    match (seen, session) {
        (Some(key), _) => Ok(key),
        (None, Err(e)) => Err(e),
        (None, Ok(_)) => bail!("ssh: {host}:{port} sent no host key"),
    }
}

/// The error for a handshake with host that failed after the server
/// presented seen: a key other than the pinned one has changed.
fn handshake_failed(
    host: &str,
    pinned: &str,
    seen: Option<&HostKey>,
    err: anyhow::Error,
) -> anyhow::Error {
    match seen {
        Some(key) if key.fingerprint != pinned => anyhow!(
            "host key changed: {host} presented {} {}, not the confirmed {pinned}. \
             If the server was reinstalled, probe it again and confirm its new key.",
            key.algorithm,
            key.fingerprint
        ),
        _ => err,
    }
}

/// SSH connection parameters surfaced through the frontend form. No Debug:
/// it holds the password or key, which must stay out of logs.
#[derive(Deserialize)]
pub struct SshTarget {
    pub host: String,
    #[serde(default = "default_port")]
    pub port: u16,
    pub username: String,

    /// The host key fingerprint the operator confirmed (see host_key).
    pub host_key: String,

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

/// Connect to target, accepting only its confirmed host key, and
/// authenticate.
pub async fn connect(target: &SshTarget) -> Result<client::Handle<HostKeyCheck>> {
    if target.password.is_none() && target.private_key_pem.is_none() {
        bail!("ssh: password or private_key_pem is required");
    }
    let pinned = target.host_key.trim();
    if pinned.is_empty() {
        bail!("ssh: confirm the server's host key first");
    }
    let (session, seen) =
        handshake(&target.host, target.port, target.timeout_secs, Some(pinned)).await;
    let mut session =
        session.map_err(|e| handshake_failed(&target.host, pinned, seen.as_ref(), e))?;

    let authed = if let Some(pw) = &target.password {
        session.authenticate_password(&target.username, pw).await?
    } else {
        let pem = target.private_key_pem.as_deref().expect("checked above");
        let key =
            russh::keys::PrivateKey::from_openssh(pem).with_context(|| "ssh: parse private key")?;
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
    session: &mut client::Handle<HostKeyCheck>,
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
            ChannelMsg::ExtendedData { data, ext: 1 } => stderr.extend_from_slice(&data),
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
    session: &mut client::Handle<HostKeyCheck>,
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
            ChannelMsg::ExtendedData { data, ext: 1 } => stderr.extend_from_slice(&data),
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

/// What `install` needs from the server: the russh session in the app, a
/// recording fake in the tests.
pub trait Remote {
    fn exec(&mut self, command: &str) -> impl Future<Output = Result<ExecResult>> + Send;
    fn upload(
        &mut self,
        remote_path: &str,
        contents: &[u8],
        mode: u32,
    ) -> impl Future<Output = Result<()>> + Send;
}

impl Remote for client::Handle<HostKeyCheck> {
    async fn exec(&mut self, command: &str) -> Result<ExecResult> {
        exec_capture(self, command).await
    }

    async fn upload(&mut self, remote_path: &str, contents: &[u8], mode: u32) -> Result<()> {
        upload_file(self, remote_path, contents, mode).await
    }
}

/// r, or an error with its exit status and output when the command failed.
fn succeeded(r: ExecResult) -> Result<ExecResult> {
    if r.status == 0 {
        return Ok(r);
    }
    let out = if r.stderr.trim().is_empty() {
        r.stdout.trim()
    } else {
        r.stderr.trim()
    };
    bail!("exit status {}: {out}", r.status)
}

/// One progress event of an install, streamed to the frontend as it
/// happens. `Done` and `Failed` close the step the last `Started` opened;
/// an install stops at its first failed step.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(tag = "event", content = "data", rename_all = "camelCase")]
pub enum InstallEvent {
    Started { label: String },
    Done { detail: String },
    Failed { error: String },
}

/// Turns each install step into its events.
struct Progress<E: FnMut(InstallEvent)> {
    emit: E,
}

impl<E: FnMut(InstallEvent)> Progress<E> {
    /// Run one step: announce label, then report the detail work returns
    /// with its value, or its error.
    async fn step_with<T>(
        &mut self,
        label: impl Into<String>,
        work: impl Future<Output = Result<(T, String)>>,
    ) -> Result<T> {
        (self.emit)(InstallEvent::Started {
            label: label.into(),
        });
        match work.await {
            Ok((value, detail)) => {
                (self.emit)(InstallEvent::Done { detail });
                Ok(value)
            }
            Err(e) => {
                (self.emit)(InstallEvent::Failed {
                    error: format!("{e:#}"),
                });
                Err(e)
            }
        }
    }

    /// step_with for a step that only reports its detail.
    async fn step(
        &mut self,
        label: impl Into<String>,
        work: impl Future<Output = Result<String>>,
    ) -> Result<()> {
        self.step_with(label, async { Ok(((), work.await?)) }).await
    }
}

/// What the wizard collected: where to install and how the server runs.
#[derive(Deserialize)]
pub struct InstallPlan {
    pub target: SshTarget,
    pub server: ServerSettings,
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

/// What the done screen shows about the installed server.
#[derive(Serialize)]
pub struct InstallReport {
    /// The host clients reach: the domain, or the address the installer used.
    pub public_host: String,
    /// The release tag installed.
    pub release: String,
    pub listeners: Vec<Listener>,
    /// How to add the server's first users.
    pub users_help: String,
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

/// How long the service gets to come up before the install checks it.
const SETTLE: Duration = Duration::from_secs(3);

/// Install Veil on plan.target, reporting each step through emit:
///   1. check the settings and render server.yaml;
///   2. connect over SSH;
///   3. read the architecture (`uname -m`);
///   4. download the matching release binary and check it against the
///      release's checksums.txt;
///   5. create /etc/veil, the state directory and BIN_DIR;
///   6. upload the binary to BIN_PATH and link BIN_LINK to it;
///   7. write /etc/veil/server.yaml, and with a join token /etc/veil/join.env;
///   8. write the systemd unit (`veil serve`, with `--panel` for a panel);
///   9. (default on) kernel network tuning, best-effort: hosts that forbid
///      sysctl writes (OpenVZ / LXC) keep their settings;
///  10. daemon-reload, enable and restart veil, so a server installed
///      before runs the new binary and unit;
///  11. after SETTLE, check the service is active and show its journal.
pub async fn install(
    plan: InstallPlan,
    emit: impl FnMut(InstallEvent) + Send,
) -> Result<InstallReport> {
    let mut progress = Progress { emit };
    let (users, server_yaml) = progress
        .step_with("check the settings", async {
            let users = Users::from_plan(plan.panel_join_token.as_deref(), plan.with_panel)?;
            let yaml = server_config::render(&plan.server, panel(&users), &plan.target.host)?;
            let summary = describe(&listeners(&plan.server));
            Ok(((users, yaml), summary))
        })
        .await?;

    let t = &plan.target;
    let mut session = progress
        .step_with(
            format!("connect to {}@{}:{}", t.username, t.host, t.port),
            async {
                let auth = if t.password.is_some() {
                    "password"
                } else {
                    "key"
                };
                Ok((
                    connect(t).await?,
                    format!("host key {}, signed in with a {auth}", t.host_key),
                ))
            },
        )
        .await?;

    let fetch =
        |arch: String| async move { release::fetch_veil(release::DEFAULT_REPO, &arch).await };
    let report = run(
        &mut session,
        &plan,
        users,
        &server_yaml,
        &mut progress,
        fetch,
        SETTLE,
    )
    .await;
    // The install's outcome stands whether or not the goodbye arrives.
    let _ = session
        .disconnect(Disconnect::ByApplication, "", "en")
        .await;
    report
}

/// The steps of install that run on the connected server.
async fn run<R, E, F, Fut>(
    remote: &mut R,
    plan: &InstallPlan,
    users: Users,
    server_yaml: &str,
    progress: &mut Progress<E>,
    fetch: F,
    settle: Duration,
) -> Result<InstallReport>
where
    R: Remote,
    E: FnMut(InstallEvent),
    F: FnOnce(String) -> Fut,
    Fut: Future<Output = Result<release::VeilBinary>>,
{
    let arch = progress
        .step_with("detect the architecture", async {
            let arch = succeeded(remote.exec("uname -m").await?)?
                .stdout
                .trim()
                .to_string();
            release::linux_asset_name(&arch)?;
            Ok((arch.clone(), arch))
        })
        .await?;

    let binary = progress
        .step_with("download the veil release", async {
            let b = fetch(arch).await?;
            let detail = format!(
                "{} {}, {:.1} MB, SHA-256 matches checksums.txt",
                b.tag,
                b.asset,
                b.bytes.len() as f64 / 1_000_000.0
            );
            Ok((b, detail))
        })
        .await?;

    progress
        .step("create directories", async {
            succeeded(
                remote
                    .exec(&format!(
                        "mkdir -p /etc/veil {STATE_DIR} {BIN_DIR} && chmod 700 {STATE_DIR} && chmod 755 {BIN_DIR}"
                    ))
                    .await?,
            )?;
            Ok(format!("/etc/veil, {STATE_DIR}, {BIN_DIR}"))
        })
        .await?;

    progress
        .step("upload the veil binary", async {
            remote.upload(BIN_PATH, &binary.bytes, 0o755).await?;
            // -n and -f replace what an older install left at the link's
            // path, the binary itself included.
            succeeded(
                remote
                    .exec(&format!("ln -sfn {BIN_PATH} {BIN_LINK}"))
                    .await?,
            )?;
            Ok(format!("{BIN_PATH}, linked from {BIN_LINK}"))
        })
        .await?;

    progress
        .step(format!("write {CONFIG_PATH}"), async {
            remote
                .upload(CONFIG_PATH, server_yaml.as_bytes(), 0o600)
                .await?;
            Ok(format!("{} bytes", server_yaml.len()))
        })
        .await?;

    // The token is readable by root only and never shown.
    if let Users::Join(env) = &users {
        progress
            .step("write the panel join token", async {
                remote.upload(JOIN_ENV_PATH, env.as_bytes(), 0o600).await?;
                Ok(JOIN_ENV_PATH.to_string())
            })
            .await?;
    }

    progress
        .step("write the systemd unit", async {
            remote
                .upload(UNIT_PATH, systemd_unit(&users).as_bytes(), 0o644)
                .await?;
            Ok(UNIT_PATH.to_string())
        })
        .await?;

    if plan.tune_network {
        progress
            .step("tune the network stack (BBR, buffers)", async {
                remote
                    .upload(SYSCTL_PATH, SYSCTL_TUNING.as_bytes(), 0o644)
                    .await?;
                // Best-effort: `;` keeps going where sysctl writes are refused,
                // and the last line names the congestion control in force.
                let tune = remote
                    .exec(&format!(
                        "modprobe tcp_bbr 2>/dev/null; sysctl -p {SYSCTL_PATH} 2>&1 | tail -3; \
                         sysctl -n net.ipv4.tcp_congestion_control"
                    ))
                    .await?;
                let cc = tune.stdout.lines().last().unwrap_or("unknown").trim();
                Ok(format!("congestion control: {cc}"))
            })
            .await?;
    }

    progress
        .step("start the veil service", async {
            succeeded(
                remote
                    .exec("systemctl daemon-reload && systemctl enable veil.service && systemctl restart veil.service")
                    .await?,
            )?;
            Ok("enabled and restarted veil.service".to_string())
        })
        .await?;

    // `systemctl restart` succeeds even when the service then exits on a bad
    // config, so the install is done only once the service stays up.
    progress
        .step("check the service is running", async {
            tokio::time::sleep(settle).await;
            let active = remote.exec("systemctl is-active veil.service").await?;
            let journal = remote
                .exec("journalctl -u veil.service --no-pager -n 8")
                .await?;
            let log = journal.stdout.trim();
            if active.status != 0 {
                bail!("veil.service is {}:\n{log}", active.stdout.trim());
            }
            Ok(log.to_string())
        })
        .await?;

    Ok(InstallReport {
        public_host: public_host(&plan.server, &plan.target.host)?.to_string(),
        release: binary.tag,
        listeners: listeners(&plan.server),
        users_help: users_help(&plan.target, &users),
    })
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

const CONFIG_PATH: &str = "/etc/veil/server.yaml";
const UNIT_PATH: &str = "/etc/systemd/system/veil.service";
const SYSCTL_PATH: &str = "/etc/sysctl.d/99-veil.conf";

/// Holds the join token as VEIL_JOIN_TOKEN, which `veil serve` reads from its
/// environment. The unit file and process command lines are readable by any
/// local user; this file is root-only.
const JOIN_ENV_PATH: &str = "/etc/veil/join.env";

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

/// Whether the node has a panel, joined or its own, and so a panel
/// credential.
fn panel(users: &Users) -> bool {
    !matches!(users, Users::Own)
}

/// The `ssh` arguments that reach target: `-p PORT USER@HOST`.
fn ssh_login(target: &SshTarget) -> String {
    format!("-p {} {}@{}", target.port, target.username, target.host)
}

/// How to add the first users of a server installed on target.
fn users_help(target: &SshTarget, users: &Users) -> String {
    match users {
        Users::Own => format!(
            "Add a user: ssh {} veil user add --db {USER_DB_PATH} --name NAME\n\
             It prints the user's key and the veil user show-config command that turns it into a veil:// link.",
            ssh_login(target)
        ),
        Users::Join(_) => {
            "This server syncs its users from the panel it joined: add them there and share the links it issues."
                .to_string()
        }
        Users::Panel => console_help(target),
    }
}

/// How to sign in to a panel run on target: create the admin login, whose
/// password `veil` prompts for, then tunnel to the console.
fn console_help(target: &SshTarget) -> String {
    let ssh = ssh_login(target);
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
{env}ExecStart={BIN_LINK} serve --config {CONFIG_PATH}{panel}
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
    use crate::server_config::PANEL_CREDENTIAL_PATH;
    use std::path::Path;

    const TOKEN: &str = "vjt1.eyJ1IjoiaHR0cHM6Ly9wYW5lbC5leGFtcGxlIn0";
    const PASSWORD: &str = "hunter2-secret";

    // Two throwaway ed25519 host keys and the fingerprints `ssh-keygen -lf`
    // prints for them.
    const KEY_A: &str =
        "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINVAfsF8cVQC7x+QHXgDLYB7jlSM0JRWYb7a7fvkDN6c";
    const FP_A: &str = "SHA256:RG0zWuE+No2DuQD5ntQZ6fyZ92M61a1USdUyAmiX4y4";
    const KEY_B: &str =
        "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDB4KMKAjQ6G2oaDLBckxJWAtpwh9i7L/2VgmyEzc0TD";
    const FP_B: &str = "SHA256:GQvf7viiollMPELo/OCSEfRIeOmQbYhdG5o0LNQVtls";

    #[tokio::test]
    async fn host_key_check_accepts_only_the_confirmed_key() {
        let a = PublicKey::from_openssh(KEY_A).unwrap();
        let b = PublicKey::from_openssh(KEY_B).unwrap();
        assert_eq!(
            HostKey::of(&a),
            HostKey {
                algorithm: "ssh-ed25519".into(),
                fingerprint: FP_A.into()
            }
        );
        for (pinned, key, trusted) in [
            (Some(FP_A), &a, true),
            (Some(FP_A), &b, false),
            (None, &a, false),
        ] {
            let seen = Arc::new(Mutex::new(None));
            let mut check = HostKeyCheck {
                pinned: pinned.map(str::to_string),
                seen: seen.clone(),
            };
            assert_eq!(
                check.check_server_key(key).await.unwrap(),
                trusted,
                "{pinned:?}"
            );
            assert_eq!(seen.lock().unwrap().as_ref(), Some(&HostKey::of(key)));
        }
    }

    #[test]
    fn a_different_host_key_is_reported_as_changed() {
        let b = HostKey::of(&PublicKey::from_openssh(KEY_B).unwrap());
        let err = handshake_failed("vpn.example", FP_A, Some(&b), anyhow!("UnknownKey"));
        let msg = err.to_string();
        assert!(
            msg.starts_with("host key changed: vpn.example presented ssh-ed25519 "),
            "{msg}"
        );
        assert!(msg.contains(FP_B) && msg.contains(FP_A), "{msg}");

        let a = HostKey::of(&PublicKey::from_openssh(KEY_A).unwrap());
        let other = handshake_failed("vpn.example", FP_A, Some(&a), anyhow!("connection reset"));
        assert_eq!(
            other.to_string(),
            "connection reset",
            "the key matched; the error is another"
        );
        let early = handshake_failed("vpn.example", FP_A, None, anyhow!("connect timeout"));
        assert_eq!(early.to_string(), "connect timeout");
    }

    fn target() -> SshTarget {
        SshTarget {
            host: "203.0.113.7".into(),
            port: 2222,
            username: "root".into(),
            host_key: FP_A.into(),
            password: Some(PASSWORD.into()),
            private_key_pem: None,
            timeout_secs: 20,
        }
    }

    fn settings() -> ServerSettings {
        ServerSettings {
            domain: String::new(),
            acme_email: String::new(),
            reality: true,
            quic: true,
            wss: true,
            reality_target: "www.microsoft.com:443".into(),
        }
    }

    fn plan(server: ServerSettings) -> InstallPlan {
        InstallPlan {
            target: target(),
            server,
            tune_network: true,
            panel_join_token: None,
            with_panel: false,
        }
    }

    /// A server that answers every command with status 0, except those
    /// containing `fail_on`, and records what it was sent.
    #[derive(Default)]
    struct FakeRemote {
        fail_on: Option<&'static str>,
        commands: Vec<String>,
        uploads: Vec<(String, Vec<u8>, u32)>,
    }

    impl Remote for FakeRemote {
        async fn exec(&mut self, command: &str) -> Result<ExecResult> {
            self.commands.push(command.to_string());
            let failed = self.fail_on.is_some_and(|f| command.contains(f));
            let stdout = match command {
                "uname -m" => "x86_64\n",
                "systemctl is-active veil.service" if failed => "failed\n",
                "systemctl is-active veil.service" => "active\n",
                _ => "",
            };
            Ok(ExecResult {
                status: if failed { 3 } else { 0 },
                stdout: stdout.to_string(),
                stderr: if failed {
                    "boom\n".into()
                } else {
                    String::new()
                },
            })
        }

        async fn upload(&mut self, remote_path: &str, contents: &[u8], mode: u32) -> Result<()> {
            self.uploads
                .push((remote_path.to_string(), contents.to_vec(), mode));
            Ok(())
        }
    }

    async fn fake_fetch(arch: String) -> Result<release::VeilBinary> {
        assert_eq!(arch, "x86_64");
        Ok(release::VeilBinary {
            tag: "v0.9.0".into(),
            asset: "veil-linux-amd64".into(),
            bytes: b"ELF".to_vec(),
        })
    }

    /// Runs the on-server steps against remote; returns the events and the
    /// outcome.
    async fn run_fake(
        remote: &mut FakeRemote,
        plan: &InstallPlan,
    ) -> (Vec<InstallEvent>, Result<InstallReport>) {
        let users = Users::from_plan(plan.panel_join_token.as_deref(), plan.with_panel).unwrap();
        let yaml = server_config::render(&plan.server, panel(&users), &plan.target.host).unwrap();
        let mut events = Vec::new();
        let mut progress = Progress {
            emit: |e| events.push(e),
        };
        let report = run(
            remote,
            plan,
            users,
            &yaml,
            &mut progress,
            fake_fetch,
            Duration::ZERO,
        )
        .await;
        (events, report)
    }

    fn labels(events: &[InstallEvent]) -> Vec<&str> {
        events
            .iter()
            .filter_map(|e| match e {
                InstallEvent::Started { label } => Some(label.as_str()),
                _ => None,
            })
            .collect()
    }

    #[tokio::test]
    async fn install_reports_every_step_and_what_it_installed() {
        let mut remote = FakeRemote::default();
        let plan = plan(settings());
        let (events, report) = run_fake(&mut remote, &plan).await;
        let report = report.unwrap();

        assert_eq!(
            labels(&events),
            [
                "detect the architecture",
                "download the veil release",
                "create directories",
                "upload the veil binary",
                "write /etc/veil/server.yaml",
                "write the systemd unit",
                "tune the network stack (BBR, buffers)",
                "start the veil service",
                "check the service is running",
            ]
        );
        // Every step opened is closed by a Done right after it.
        for pair in events.chunks(2) {
            assert!(
                matches!(
                    pair,
                    [InstallEvent::Started { .. }, InstallEvent::Done { .. }]
                ),
                "{pair:?}"
            );
        }
        let paths: Vec<&str> = remote.uploads.iter().map(|(p, ..)| p.as_str()).collect();
        assert_eq!(paths, [BIN_PATH, CONFIG_PATH, UNIT_PATH, SYSCTL_PATH]);
        assert_eq!(remote.uploads[0].1, b"ELF");
        assert_eq!(remote.uploads[1].2, 0o600, "server.yaml is root-only");

        assert_eq!(report.public_host, "203.0.113.7");
        assert_eq!(report.release, "v0.9.0");
        assert_eq!(
            describe(&report.listeners),
            "reality tcp/443, quic udp/443, wss tcp/2053"
        );
        assert!(
            report
                .users_help
                .contains("veil user add --db /var/lib/veil/users.db"),
            "{}",
            report.users_help
        );
    }

    #[tokio::test]
    async fn install_stops_at_the_failing_step_with_its_error() {
        let mut remote = FakeRemote {
            fail_on: Some("systemctl daemon-reload"),
            ..Default::default()
        };
        let (events, report) = run_fake(&mut remote, &plan(settings())).await;
        assert!(report.is_err());
        assert_eq!(labels(&events).last(), Some(&"start the veil service"));
        assert_eq!(
            events.last(),
            Some(&InstallEvent::Failed {
                error: "exit status 3: boom".into()
            })
        );
        assert!(!remote.commands.iter().any(|c| c.contains("is-active")));
    }

    #[tokio::test]
    async fn a_service_that_does_not_stay_up_fails_the_install() {
        let mut remote = FakeRemote {
            fail_on: Some("is-active"),
            ..Default::default()
        };
        let (events, report) = run_fake(&mut remote, &plan(settings())).await;
        assert!(report.is_err());
        let Some(InstallEvent::Failed { error }) = events.last() else {
            panic!("{events:?}");
        };
        assert!(error.starts_with("veil.service is failed"), "{error}");
    }

    #[tokio::test]
    async fn events_never_carry_the_password_or_the_join_token() {
        let mut remote = FakeRemote::default();
        let mut joining = plan(settings());
        joining.panel_join_token = Some(TOKEN.into());
        let (events, report) = run_fake(&mut remote, &joining).await;
        report.unwrap();
        let json = serde_json::to_string(&events).unwrap();
        assert!(!json.contains(PASSWORD) && !json.contains(TOKEN), "{json}");
        assert!(labels(&events).contains(&"write the panel join token"));
        let token = remote
            .uploads
            .iter()
            .find(|(p, ..)| p == JOIN_ENV_PATH)
            .unwrap();
        assert_eq!(token.2, 0o600);
    }

    #[test]
    fn the_wizards_plan_deserializes() {
        // The shape sshInstall in src/main.js sends.
        let plan: InstallPlan = serde_json::from_str(
            r#"{"target":{"host":"203.0.113.7","port":22,"username":"root","password":"pw",
                          "host_key":"SHA256:RG0zWuE+No2DuQD5ntQZ6fyZ92M61a1USdUyAmiX4y4"},
                "server":{"domain":"","acme_email":"","reality_target":"www.microsoft.com:443",
                          "reality":true,"quic":true,"wss":false},
                "with_panel":true}"#,
        )
        .unwrap();
        assert!(plan.tune_network && plan.with_panel && plan.panel_join_token.is_none());
        assert_eq!(
            describe(&listeners(&plan.server)),
            "reality tcp/443, quic udp/443"
        );
        assert_eq!(plan.target.timeout_secs, 20);
    }

    #[test]
    fn events_reach_the_frontend_tagged() {
        let json = serde_json::to_string(&InstallEvent::Started { label: "x".into() }).unwrap();
        assert_eq!(json, r#"{"event":"started","data":{"label":"x"}}"#);
    }

    #[test]
    fn standalone_node_unit_runs_plain_serve() {
        let unit = systemd_unit(&Users::Own);
        assert!(
            unit.contains("ExecStart=/usr/local/bin/veil serve --config /etc/veil/server.yaml\n")
        );
        assert!(!unit.contains("EnvironmentFile") && !unit.contains("--join"));
        assert!(!unit.contains("--panel"));
    }

    #[test]
    fn joining_node_reads_its_token_from_the_root_only_file() {
        let unit = systemd_unit(&Users::Join(format!("VEIL_JOIN_TOKEN={TOKEN}\n")));
        assert!(unit.contains("EnvironmentFile=/etc/veil/join.env\n"));
        assert!(
            unit.contains("ExecStart=/usr/local/bin/veil serve --config /etc/veil/server.yaml\n")
        );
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
        assert!(
            cmd.contains("tmp=$(mktemp '/etc/veil/join.env.XXXXXX')"),
            "{cmd}"
        );
        assert!(!cmd.contains("> '/etc/veil/join.env'"), "{cmd}");
        let chmod = cmd
            .find("chmod 600 \"$tmp\"")
            .expect("chmod of the temp file");
        let rename = cmd
            .find("mv -f \"$tmp\" '/etc/veil/join.env'")
            .expect("rename into place");
        assert!(
            chmod < rename,
            "the mode is set before the file takes the name"
        );
    }

    #[test]
    fn unit_lets_an_update_replace_the_binary_and_nothing_else_outside_state() {
        let unit = systemd_unit(&Users::Own);
        assert!(unit.contains("ProtectSystem=strict\n"), "{unit}");
        assert!(
            unit.contains(&format!("ExecStart={BIN_LINK} serve ")),
            "{unit}"
        );
        let writable: Vec<&str> = unit
            .lines()
            .filter_map(|l| l.strip_prefix("ReadWritePaths="))
            .flat_map(str::split_whitespace)
            .collect();
        assert_eq!(writable, [STATE_DIR, BIN_DIR]);
        // An update writes its temp file beside the binary the symlink
        // resolves to; Sigstore's root is cached beside the credential.
        let bin_dir = Path::new(BIN_PATH).parent().unwrap();
        let sigstore = Path::new(PANEL_CREDENTIAL_PATH)
            .parent()
            .unwrap()
            .join("sigstore");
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
    fn panel_and_join_token_exclude_each_other() {
        assert!(Users::from_plan(Some(TOKEN), true).is_err());
        assert!(matches!(
            Users::from_plan(None, true).unwrap(),
            Users::Panel
        ));
        assert!(matches!(
            Users::from_plan(Some(TOKEN), false).unwrap(),
            Users::Join(_)
        ));
        assert!(matches!(
            Users::from_plan(Some(" "), false).unwrap(),
            Users::Own
        ));
    }

    #[test]
    fn panel_users_help_tunnels_to_the_loopback_console() {
        let help = users_help(&target(), &Users::Panel);
        let create = "ssh -t -p 2222 root@203.0.113.7 veil panel admin create --username admin";
        assert!(help.contains(create), "{help}");
        assert!(
            help.contains("ssh -N -L 8080:127.0.0.1:8080 -p 2222 root@203.0.113.7"),
            "{help}"
        );
        assert!(help.contains("http://localhost:8080/"), "{help}");
    }
}
