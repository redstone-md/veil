// Veil Installer — GitHub Release lookup helper.
//
// Lets the SSH workflow download the matching `veil` binary from
// the project's latest tagged release rather than asking the
// operator to file-pick one. The chosen platform comes from a
// remote `uname -m` capture so the binary always matches the
// target VPS, not the operator's desktop.

use anyhow::{anyhow, bail, Context, Result};
use serde::Deserialize;
use sha2::{Digest, Sha256};

/// Default upstream repository.
pub const DEFAULT_REPO: &str = "redstone-md/veil";

/// Subset of the GitHub Releases API response.
#[derive(Debug, Deserialize)]
pub struct Release {
    pub tag_name: String,
    pub assets: Vec<Asset>,
}

/// One asset on a release.
#[derive(Debug, Deserialize)]
pub struct Asset {
    pub name: String,
    pub browser_download_url: String,
}

/// Fetch the `latest` release metadata from GitHub.
pub async fn latest(repo: &str) -> Result<Release> {
    let url = format!("https://api.github.com/repos/{repo}/releases/latest");
    let client = http_client()?;
    let resp = client
        .get(&url)
        .header("Accept", "application/vnd.github+json")
        .header("X-GitHub-Api-Version", "2022-11-28")
        .send()
        .await
        .with_context(|| format!("GET {url}"))?;
    if !resp.status().is_success() {
        let status = resp.status();
        let body = resp.text().await.unwrap_or_default();
        bail!("github releases: HTTP {status}: {body}");
    }
    let r: Release = resp.json().await.context("decode release JSON")?;
    Ok(r)
}

/// The CI-canonical name of the Linux server binary for a remote
/// `uname -m`, e.g. `veil-linux-amd64` (release.yml builds amd64 and
/// arm64).
pub fn linux_asset_name(uname_m: &str) -> Result<String> {
    let arch = match uname_m.trim() {
        "x86_64" | "amd64" => "amd64",
        "aarch64" | "arm64" => "arm64",
        other => bail!("unsupported architecture {other:?}"),
    };
    Ok(format!("veil-linux-{arch}"))
}

/// Look up the asset on the release whose name matches the target
/// platform.
pub fn pick_asset<'r>(release: &'r Release, asset_name: &str) -> Result<&'r Asset> {
    release
        .assets
        .iter()
        .find(|a| a.name == asset_name)
        .ok_or_else(|| {
            anyhow!(
                "no asset named {asset_name:?} on release {}",
                release.tag_name
            )
        })
}

/// Download an asset's contents into memory.
pub async fn download(asset: &Asset) -> Result<Vec<u8>> {
    let client = http_client()?;
    let resp = client
        .get(&asset.browser_download_url)
        .header("Accept", "application/octet-stream")
        .send()
        .await
        .with_context(|| format!("GET {}", asset.browser_download_url))?;
    if !resp.status().is_success() {
        let status = resp.status();
        bail!("download: HTTP {status}");
    }
    let bytes = resp.bytes().await.context("read asset body")?;
    Ok(bytes.to_vec())
}

/// The Linux `veil` binary of a release, checked against its
/// `checksums.txt`.
pub struct VeilBinary {
    pub tag: String,
    pub asset: String,
    pub bytes: Vec<u8>,
}

/// Download the latest release's Linux binary for a remote `uname -m` and
/// check its SHA-256 against the release's `checksums.txt`. The checksum
/// catches a truncated or swapped download; the Sigstore signature, which
/// `veil update apply --cosign` checks, is not verified here.
pub async fn fetch_veil(repo: &str, uname_m: &str) -> Result<VeilBinary> {
    let release = latest(repo).await?;
    let asset = linux_asset_name(uname_m)?;
    let bytes = download(pick_asset(&release, &asset)?).await?;
    let sums = download(pick_asset(&release, "checksums.txt")?).await?;
    let want = expected_sha256(&String::from_utf8_lossy(&sums), &asset)?;
    let got = hex::encode(Sha256::digest(&bytes));
    if got != want {
        bail!("{asset}: SHA-256 {got} does not match checksums.txt ({want})");
    }
    Ok(VeilBinary {
        tag: release.tag_name,
        asset,
        bytes,
    })
}

/// The SHA-256 `checksums.txt` (`sha256sum` output) lists for asset.
fn expected_sha256(checksums: &str, asset: &str) -> Result<String> {
    checksums
        .lines()
        .filter_map(|l| l.split_once(char::is_whitespace))
        .find(|(_, name)| name.trim_start().trim_start_matches('*') == asset)
        .map(|(sum, _)| sum.to_ascii_lowercase())
        .ok_or_else(|| anyhow!("{asset} is not in checksums.txt"))
}

fn http_client() -> Result<reqwest::Client> {
    reqwest::Client::builder()
        .user_agent(concat!("veil-installer/", env!("CARGO_PKG_VERSION")))
        .build()
        .context("build http client")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn linux_asset_follows_the_remote_arch() {
        assert_eq!(linux_asset_name("x86_64\n").unwrap(), "veil-linux-amd64");
        assert_eq!(linux_asset_name("aarch64").unwrap(), "veil-linux-arm64");
        assert!(linux_asset_name("armv7l").is_err());
    }

    #[test]
    fn checksum_is_read_for_the_named_asset_only() {
        let sums = "AAAA  veil-linux-amd64.sigstore\n\
                    bbbb  veil-linux-amd64\n\
                    cccc *veil-linux-arm64\n";
        assert_eq!(expected_sha256(sums, "veil-linux-amd64").unwrap(), "bbbb");
        assert_eq!(expected_sha256(sums, "veil-linux-arm64").unwrap(), "cccc");
        assert!(expected_sha256(sums, "veil-darwin-arm64").is_err());
    }
}
