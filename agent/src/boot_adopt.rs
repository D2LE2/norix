//! Agent start-up order (I1) and versioned node inventory (#315).
//!
//! Restarting the agent must not restart the workloads. On boot it scans the node, reports
//! what it found and only then applies desired state. While the control plane is unreachable
//! the containers are left alone.

use std::future::Future;
use std::sync::atomic::{AtomicI64, Ordering};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::Result;
use tokio::time::sleep;
use tracing::{info, warn};

use crate::client::{NodeInventory, ObservedReplica};

/// Numbers the inventories of this process so the control plane can drop late ones.
pub struct InventoryVersion {
    boot_id: String,
    sequence: AtomicI64,
}

impl InventoryVersion {
    pub fn new() -> Self {
        Self {
            boot_id: random_id(),
            sequence: AtomicI64::new(0),
        }
    }

    /// Call it right after the scan: a higher sequence must mean a more recent view.
    pub fn stamp(&self, replicas: Vec<ObservedReplica>) -> NodeInventory {
        NodeInventory {
            boot_id: self.boot_id.clone(),
            sequence: self.sequence.fetch_add(1, Ordering::SeqCst) + 1,
            replicas,
        }
    }
}

/// Retries `report` until the control plane accepts it, then hands its answer to `apply`.
///
/// `apply` consumes the answer of a successful report, so it cannot run before one.
pub async fn report_then_apply<T, R, RFut, A, AFut>(
    mut report: R,
    apply: A,
    initial_backoff: Duration,
    max_backoff: Duration,
) where
    R: FnMut() -> RFut,
    RFut: Future<Output = Result<T>>,
    A: FnOnce(T) -> AFut,
    AFut: Future<Output = ()>,
{
    let mut backoff = initial_backoff;
    let desired = loop {
        match report().await {
            Ok(desired) => break desired,
            Err(error) => {
                let wait = with_jitter(backoff);
                warn!(%error, retry_in = ?wait, "boot inventory not accepted yet; leaving containers untouched");
                sleep(wait).await;
                backoff = backoff.saturating_mul(2).min(max_backoff);
            }
        }
    };
    info!("boot inventory accepted; applying desired state");
    apply(desired).await;
}

/// 50–100 % of `backoff`, so a fleet does not hit a recovering control plane in lockstep.
fn with_jitter(backoff: Duration) -> Duration {
    let half = backoff / 2;
    let spread = half.as_millis() as u64;
    if spread == 0 {
        return backoff;
    }
    half + Duration::from_millis(clock_nanos() as u64 % (spread + 1))
}

fn clock_nanos() -> u128 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|elapsed| elapsed.as_nanos())
        .unwrap_or_default()
}

fn random_id() -> String {
    std::fs::read_to_string("/proc/sys/kernel/random/uuid")
        .map(|id| id.trim().to_string())
        .unwrap_or_else(|_| format!("{:x}-{:x}", std::process::id(), clock_nanos()))
}

#[cfg(test)]
mod tests {
    use super::{with_jitter, InventoryVersion};
    use std::time::Duration;

    #[test]
    fn versions_grow_within_a_boot_and_differ_between_boots() {
        let boot = InventoryVersion::new();
        let (first, second) = (boot.stamp(vec![]), boot.stamp(vec![]));
        assert_eq!((first.sequence, second.sequence), (1, 2));
        assert_eq!(first.boot_id, second.boot_id);
        assert_ne!(first.boot_id, InventoryVersion::new().stamp(vec![]).boot_id);
    }

    #[test]
    fn jitter_stays_between_half_and_full_backoff() {
        let backoff = Duration::from_secs(4);
        for _ in 0..100 {
            let wait = with_jitter(backoff);
            assert!(wait >= backoff / 2 && wait <= backoff, "{wait:?}");
        }
    }
}
