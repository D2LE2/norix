//! Copies of sandboxes outside of their node (#427): one encrypted file in the S3 of the organization, that another
//! node can start from.
//!
//! Each copy has a key of its own, that the panel makes and keeps. The file is a line of blocks with AES-256-GCM. The
//! number of a block is part of its seal, and so is being the last one: a file that was changed, cut or mixed with
//! another is refused.

use std::path::Path;
use std::process::Stdio;

use anyhow::{anyhow, bail, ensure, Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use ring::aead::{Aad, LessSafeKey, Nonce, UnboundKey, AES_256_GCM};
use serde_json::{json, Value};
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};
use tokio::sync::mpsc;

use crate::managed_db_ops::succeeded;
use crate::sandbox_channel::{Input, Output};
use crate::volume_ops::{finish, http_client, send_part};

const BLOCK: usize = 1 << 20;
const SEAL: usize = 16;
/// S3 accepts 10,000 of these: 312 GiB.
const PART: usize = 32 << 20;

struct Lock {
    key: LessSafeKey,
    next: u64,
}

impl Lock {
    fn new(key: &str) -> Result<Self> {
        let key = B64.decode(key).context("the key of the copy")?;
        let key = UnboundKey::new(&AES_256_GCM, &key).map_err(|_| anyhow!("a wrong key"))?;
        Ok(Self {
            key: LessSafeKey::new(key),
            next: 0,
        })
    }

    /// Each key has one file, so the number of the block never comes twice with it.
    fn turn(&mut self) -> Nonce {
        let mut nonce = [0; 12];
        nonce[4..].copy_from_slice(&self.next.to_be_bytes());
        self.next += 1;
        Nonce::assume_unique_for_key(nonce)
    }

    fn close(&mut self, block: &mut Vec<u8>, last: bool) -> Result<()> {
        let nonce = self.turn();
        self.key
            .seal_in_place_append_tag(nonce, Aad::from([last as u8]), block)
            .map_err(|_| anyhow!("could not encrypt the copy"))
    }

    fn open<'a>(&mut self, block: &'a mut [u8], last: bool) -> Result<&'a [u8]> {
        let nonce = self.turn();
        self.key
            .open_in_place(nonce, Aad::from([last as u8]), block)
            .map(|block| &*block)
            .map_err(|_| anyhow!("the copy is damaged, or somebody changed it"))
    }
}

/// Fills it, or less when nothing more comes.
async fn read_block(from: &mut (impl AsyncRead + Unpin), size: usize) -> Result<Vec<u8>> {
    let mut block = Vec::with_capacity(size + SEAL);
    from.take(size as u64).read_to_end(&mut block).await?;
    Ok(block)
}

/// The panel gives the address of each part when it is time to send it.
async fn address(
    keys: &mut mpsc::UnboundedReceiver<Input>,
    output: &Output,
    part: usize,
) -> Result<String> {
    let ask = json!({ "part": part }).to_string() + "\n";
    output
        .data(crate::sandbox_channel::STDOUT, ask.as_bytes())
        .await?;
    let mut text = Vec::new();
    while !text.ends_with(b"\n") {
        match keys.recv().await {
            Some(Input::Data(data)) => {
                output.took(data.len() + crate::sandbox_channel::COST).await;
                text.extend(data);
            }
            _ => bail!("the panel stopped the copy"),
        }
    }
    Ok(String::from_utf8(text)?.trim().into())
}

/// Encrypts what a program writes, and sends it. The answer has what S3 needs to join the parts.
pub(crate) async fn send(
    mut from: Child,
    key: &str,
    keys: &mut mpsc::UnboundedReceiver<Input>,
    output: &Output,
) -> Result<Value> {
    let mut lock = Lock::new(key)?;
    let mut source = from.stdout.take().context("the output of the copy")?;
    let http = http_client()?;
    let (mut etags, mut size) = (Vec::new(), 0);
    let mut part = Vec::with_capacity(PART + BLOCK + SEAL);
    let mut block = read_block(&mut source, BLOCK).await?;
    let mut last = false;
    while !last {
        let next = read_block(&mut source, BLOCK).await?;
        last = next.is_empty();
        if last {
            // Before the end is sealed: half of a copy is not a copy.
            let end = from.wait().await?;
            ensure!(end.success(), "could not pack the copy: {end}");
        }
        lock.close(&mut block, last)?;
        part.append(&mut block);
        block = next;
        if part.len() >= PART || last {
            size += part.len();
            let url = address(keys, output, etags.len() + 1).await?;
            let url = |_| std::future::ready(Ok(url.clone()));
            let full = std::mem::replace(&mut part, Vec::with_capacity(PART + BLOCK + SEAL));
            etags.push(send_part(&http, &url, etags.len() + 1, full).await?);
        }
    }
    Ok(json!({"etags": etags, "bytes": size}))
}

/// The other way. The program gets nothing that was not checked, and its caller throws away what it did when this
/// fails.
pub(crate) async fn receive(url: &str, key: &str, mut into: Child) -> Result<()> {
    let mut lock = Lock::new(key)?;
    let mut to = into.stdin.take().context("the input of the copy")?;
    let response = http_client()?.get(url).send().await;
    let mut response = succeeded(response, "download the copy").await?;
    let mut waiting: Vec<u8> = Vec::new();
    let copied = async {
        loop {
            let chunk = response.chunk().await.map_err(|error| error.without_url());
            let chunk = chunk.context("download the copy")?;
            let end = chunk.is_none();
            waiting.extend(chunk.unwrap_or_default());
            // One that is whole can be the last one: it waits until something comes after it.
            while waiting.len() > BLOCK + SEAL {
                let rest = waiting.split_off(BLOCK + SEAL);
                to.write_all(lock.open(&mut waiting, false)?).await?;
                waiting = rest;
            }
            if end {
                to.write_all(lock.open(&mut waiting, true)?).await?;
                return Ok(());
            }
        }
    };
    let copied: Result<()> = copied.await;
    drop(to);
    if copied.is_err() {
        let _ = into.kill().await;
        return copied;
    }
    finish(into).await.context("unpack the copy")
}

/// `tar` for the folders of a micro-VM, and `docker` for the image of a container.
pub(crate) fn pack(script: &str, args: &[&Path], input: bool) -> Result<Child> {
    let pipe = |yes: bool| if yes { Stdio::piped() } else { Stdio::null() };
    Command::new("bash")
        .args(["-c", &format!("set -eo pipefail; {script}"), "norix"])
        .args(args)
        .stdin(pipe(input))
        .stdout(pipe(!input))
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .context("start the program that packs the copy")
}

/// The memory of a micro-VM only goes on with the same hypervisor and the same processor.
pub(crate) fn platform(hypervisor: &str) -> Result<String> {
    use sha2::{Digest, Sha256};
    let text = std::fs::read_to_string("/proc/cpuinfo")?;
    let first = text.split("\n\n").next().unwrap_or_default();
    let mut hash = Sha256::new();
    for line in first.lines() {
        let name = line.split('\t').next().unwrap_or_default();
        if [
            "vendor_id",
            "cpu family",
            "model",
            "flags",
            "Features",
            "CPU part",
        ]
        .contains(&name)
        {
            hash.update(line);
        }
    }
    let hash: String = hash.finalize()[..8]
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect();
    ensure!(
        !hypervisor.is_empty(),
        "the hypervisor does not say its version"
    );
    Ok(format!("{hypervisor} {hash}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sealed(blocks: &[&[u8]]) -> Vec<Vec<u8>> {
        let mut lock = Lock::new(&B64.encode([7; 32])).unwrap();
        let count = blocks.len();
        let close = |(n, block): (usize, &&[u8])| {
            let mut block = block.to_vec();
            lock.close(&mut block, n + 1 == count).unwrap();
            block
        };
        blocks.iter().enumerate().map(close).collect()
    }

    fn opened(blocks: &[Vec<u8>], key: [u8; 32]) -> Result<Vec<u8>> {
        let mut lock = Lock::new(&B64.encode(key))?;
        let mut out = Vec::new();
        for (n, block) in blocks.iter().enumerate() {
            out.extend(lock.open(&mut block.clone(), n + 1 == blocks.len())?);
        }
        Ok(out)
    }

    #[test]
    fn a_copy_that_somebody_touched_is_refused() {
        let file = sealed(&[b"one", b"two", b"three"]);
        assert_eq!(opened(&file, [7; 32]).unwrap(), b"onetwothree");
        assert!(opened(&file, [8; 32]).is_err(), "another key");
        assert!(opened(&file[..2], [7; 32]).is_err(), "without its end");
        assert!(opened(&file[1..], [7; 32]).is_err(), "without its start");
        let mixed = [file[1].clone(), file[0].clone(), file[2].clone()];
        assert!(opened(&mixed, [7; 32]).is_err(), "in another order");
        let mut changed = file.clone();
        changed[0][1] ^= 1;
        assert!(opened(&changed, [7; 32]).is_err(), "changed");
        assert!(!file.concat().windows(3).any(|part| part == b"two"));
        assert!(Lock::new("short").is_err());
    }
}
