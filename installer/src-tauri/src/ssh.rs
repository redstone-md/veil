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
//     creates an admin login + the first user, and starts the
//     service.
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

/// Host-key policy: trust on first use, then pin.
///
/// With no pinned fingerprint the key is accepted and recorded, and
/// the caller returns the fingerprint to the UI, which shows it and
/// stores it for this host. Every later connection passes that pin and
/// is refused if the server presents a different key — so the root
/// password / SSH key and the uploaded binary cannot be handed to a
/// machine-in-the-middle after the first contact.
pub struct PinnedHostKey {
    expected: Option<String>,
    seen: Arc<std::sync::Mutex<Option<String>>>,
}

/// SHA-256 fingerprint in OpenSSH notation ("SHA256:base64").
pub fn fingerprint(key: &russh::keys::PublicKey) -> String {
    key.fingerprint(russh::keys::HashAlg::Sha256).to_string()
}

impl Handler for PinnedHostKey {
    type Error = russh::Error;

    fn check_server_key(
        &mut self,
        server_public_key: &russh::keys::PublicKeyOrCertificate,
    ) -> impl std::future::Future<Output = Result<bool, Self::Error>> + Send {
        // A host certificate is pinned by the key it certifies.
        let fp = fingerprint(&server_public_key.public_key());
        let ok = match &self.expected {
            Some(want) => want.trim() == fp,
            None => true,
        };
        *self.seen.lock().expect("host key mutex") = Some(fp);
        async move { Ok(ok) }
    }
}

pub type Session = client::Handle<PinnedHostKey>;

/// SSH connection parameters surfaced through the frontend form.
#[derive(Debug, Deserialize, Serialize, Clone)]
pub struct SshTarget {
    pub host: String,
    #[serde(default = "default_port")]
    pub port: u16,
    // The UI historically sent `user`; accept both.
    #[serde(alias = "user")]
    pub username: String,

    /// Pinned host-key fingerprint ("SHA256:..."). None = first
    /// contact (trust on first use; the fingerprint is reported back).
    #[serde(default)]
    pub host_key_sha256: Option<String>,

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
    /// Fingerprint of the server's host key on this connection.
    #[serde(default)]
    pub host_key_sha256: Option<String>,
}

/// Connect, run one command, return its capture. Used by the frontend
/// for cheap one-shot probes (`uname -a`, `df -h /`, etc).
pub async fn run_one(target: &SshTarget, command: &str) -> Result<ExecResult> {
    let (mut session, fp) = connect_pinned(target).await?;
    let result = exec_capture(&mut session, command).await;
    let _ = session
        .disconnect(Disconnect::ByApplication, "", "en")
        .await;
    result.map(|mut r| {
        r.host_key_sha256 = Some(fp);
        r
    })
}

/// Build the russh config and authenticate.
pub async fn connect(target: &SshTarget) -> Result<Session> {
    connect_pinned(target).await.map(|(s, _)| s)
}

/// connect, also returning the host-key fingerprint seen.
pub async fn connect_pinned(target: &SshTarget) -> Result<(Session, String)> {
    if target.password.is_none() && target.private_key_pem.is_none() {
        bail!("ssh: password or private_key_pem is required");
    }
    let cfg = Arc::new(client::Config {
        inactivity_timeout: Some(Duration::from_secs(30)),
        ..Default::default()
    });
    let addr = format!("{}:{}", target.host, target.port);
    let seen = Arc::new(std::sync::Mutex::new(None));
    let handler = PinnedHostKey {
        expected: target.host_key_sha256.clone().filter(|s| !s.trim().is_empty()),
        seen: seen.clone(),
    };
    let connected = tokio::time::timeout(Duration::from_secs(target.timeout_secs), async {
        client::connect(cfg, addr, handler).await
    })
    .await
    .map_err(|_| anyhow!("ssh: connect timeout"))?;
    let fp = seen.lock().expect("host key mutex").clone().unwrap_or_default();
    let mut session = match connected {
        Ok(s) => s,
        Err(e) => {
            if let Some(want) = &target.host_key_sha256 {
                if !fp.is_empty() && want.trim() != fp {
                    bail!(
                        "ssh: HOST KEY CHANGED for {} — expected {want}, got {fp}. \
                         Refusing to connect (possible interception). If the server \
                         was reinstalled, clear the pinned key and verify the new one \
                         out of band.",
                        target.host
                    );
                }
            }
            return Err(anyhow::Error::new(e).context("ssh: tcp/handshake failed"));
        }
    };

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
    Ok((session, fp))
}

/// Run a command, capture its stdout, stderr, and exit status.
pub async fn exec_capture(
    session: &mut Session,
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
        host_key_sha256: None,
    })
}

/// Upload bytes to an absolute remote path. The directory is
/// expected to already exist (use exec_capture("mkdir -p ...") first
/// when in doubt).
pub async fn upload_file(
    session: &mut Session,
    remote_path: &str,
    contents: &[u8],
    mode: u32,
) -> Result<()> {
    // Use the cat-redirect idiom rather than russh-sftp because the
    // sftp subsystem may be disabled on minimal sshd configs and
    // the cat path works against any POSIX shell.
    let mut channel = session.channel_open_session().await?;
    // Write a private temp file, set its mode, then rename it into
    // place: a config with keys is never briefly world-readable, and a
    // running binary is replaced atomically instead of being truncated.
    let cmd = format!(
        "umask 077 && cat > '{p}.veil-tmp' && chmod {:o} '{p}.veil-tmp' && mv -f '{p}.veil-tmp' '{p}'",
        mode,
        p = remote_path
    );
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

/// Higher-level deployment driver.
///
/// Steps:
///   1. probe the host (uname / disk / arch).
///   2. mkdir /etc/veil /var/lib/veil.
///   3. upload the bundled `veil` binary to /usr/local/bin/veil.
///   4. write /etc/veil/server.yaml with the provided contents.
///   5. write a systemd unit (`veil.service`) that runs `veil serve`.
///   5b. (optional, default on) kernel network tuning — BBR + fq and
///       socket buffers sized for long-haul paths. Best-effort: hosts
///       that forbid sysctl writes (OpenVZ / LXC) just skip it.
///   6. systemctl daemon-reload && systemctl enable --now veil.
///   7. tail journalctl for ~3 seconds to confirm the listener
///      message appears.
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
        "mkdir -p /etc/veil /var/lib/veil && chmod 700 /var/lib/veil",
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
    upload_file(&mut session, "/usr/local/bin/veil", &bytes, 0o755).await?;
    steps.push(InstallStep {
        label: "upload veil binary".to_string(),
        ok: true,
        detail: format!("{} bytes", bytes.len()),
    });

    // 4. write server.yaml
    upload_file(
        &mut session,
        "/etc/veil/server.yaml",
        plan.server_yaml.as_bytes(),
        0o600,
    )
    .await?;
    steps.push(InstallStep {
        label: "write /etc/veil/server.yaml".to_string(),
        ok: true,
        detail: format!("{} bytes", plan.server_yaml.len()),
    });

    // 5. systemd unit
    let unit = SYSTEMD_UNIT_TEMPLATE.to_string();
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
        "systemctl daemon-reload && systemctl enable --now veil.service",
    )
    .await?;
    steps.push(InstallStep {
        label: "systemctl enable --now".to_string(),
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

    let _ = session
        .disconnect(Disconnect::ByApplication, "", "en")
        .await;
    Ok(steps)
}

/// Use the same systemd unit shape as the manual deployment recipe.
const SYSTEMD_UNIT_TEMPLATE: &str = r#"[Unit]
Description=Veil VPN server
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/veil serve --config /etc/veil/server.yaml
Restart=on-failure
RestartSec=5s
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictNamespaces=true
RestrictSUIDSGID=true
RestrictRealtime=true
LockPersonality=true
SystemCallArchitectures=native
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
User=root
StateDirectory=veil
ConfigurationDirectory=veil
ProtectSystem=strict
ReadWritePaths=/var/lib/veil
ProtectHome=true
PrivateTmp=true
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
"#;

