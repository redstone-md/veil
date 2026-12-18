// Veil Installer — SSH session.
//
// Wraps russh in a small, opinionated surface for the Tauri commands in
// lib.rs and the install driver in install.rs. The frontend never speaks
// SSH directly.
//
//   * host_key / connect: trust on first use. The operator confirms the
//     host key host_key reads; connect accepts only that key, then signs
//     in with a password or a private key.
//   * exec_capture: run a command, capture stdout/stderr/status.
//   * upload_file: write bytes to a remote path through `cat`.

use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use anyhow::{anyhow, bail, Context, Result};
use russh::client::{self, Handler};
use russh::keys::{HashAlg, PrivateKeyWithHashAlg, PublicKey};
use russh::{ChannelMsg, Disconnect};
use serde::{Deserialize, Serialize};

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

#[cfg(test)]
mod tests {
    use super::*;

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
}
