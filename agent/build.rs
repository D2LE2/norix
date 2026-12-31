//! Puts `norix-guest`, the first program of a micro-VM, inside the agent: they always are the same version.
//! It is a program for musl, built before (`scripts/microvm/build-guest.sh`). Without it the agent works, and
//! does not offer micro-VMs.

fn main() {
    println!("cargo:rerun-if-env-changed=NORIX_GUEST_BIN");
    let out = std::path::Path::new(&std::env::var("OUT_DIR").unwrap()).join("norix-guest");
    match std::env::var("NORIX_GUEST_BIN") {
        Ok(path) if !path.is_empty() => {
            println!("cargo:rerun-if-changed={path}");
            std::fs::copy(&path, &out).unwrap_or_else(|error| panic!("{path}: {error}"));
        }
        _ => std::fs::write(&out, "").unwrap(),
    }
}
