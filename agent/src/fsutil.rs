//! Files and directories that hold secrets: only the agent user can read them (#370).

use std::fs::{self, DirBuilder, OpenOptions, Permissions};
use std::io::{self, Write};
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt, PermissionsExt};
use std::path::{Component, Path, PathBuf};

use anyhow::{bail, Context, Result};

/// Writes `path` with mode 0600, also when an older version left it open to everybody.
pub(crate) fn write_private(path: &Path, contents: impl AsRef<[u8]>) -> io::Result<()> {
    let mut file = OpenOptions::new()
        .write(true)
        .create(true)
        .truncate(true)
        .mode(0o600)
        .open(path)?;
    file.set_permissions(Permissions::from_mode(0o600))?;
    file.write_all(contents.as_ref())
}

/// Creates `path` with mode 0700, or closes it if it already exists. Only for directories that
/// belong to Norix: never call it with a path the operator chose.
pub(crate) fn private_dir(path: &Path) -> io::Result<()> {
    create_private_dir(path)?;
    fs::set_permissions(path, Permissions::from_mode(0o700))
}

/// Creates `path` with mode 0700. An existing directory keeps its mode.
pub(crate) fn create_private_dir(path: &Path) -> io::Result<()> {
    DirBuilder::new().recursive(true).mode(0o700).create(path)
}

/// The real path of a file of a repository. The repository belongs to the user, so its paths and
/// its symbolic links must not reach other files of the server (#374).
pub(crate) fn confine_to(root: &Path, path: &str) -> Result<PathBuf> {
    let relative = Path::new(path);
    if relative.is_absolute() || relative.components().any(|c| c == Component::ParentDir) {
        bail!("path outside repository: {path}");
    }
    let root = root.canonicalize().context("resolve checkout")?;
    let resolved = root
        .join(relative)
        .canonicalize()
        .with_context(|| format!("{path} not found in repository"))?;
    if !resolved.starts_with(&root) {
        bail!("path outside repository: {path}");
    }
    Ok(resolved)
}

#[cfg(test)]
pub(crate) fn mode(path: &Path) -> u32 {
    fs::metadata(path).unwrap().permissions().mode() & 0o777
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_repository_reaches_only_its_own_files() {
        let dir = std::env::temp_dir().join(format!("norix-confine-{}", std::process::id()));
        let root = dir.join("src");
        fs::create_dir_all(root.join("docker")).unwrap();
        fs::write(root.join("docker/Dockerfile"), "FROM scratch").unwrap();
        fs::write(dir.join("secret"), "x").unwrap();
        std::os::unix::fs::symlink("../secret", root.join("Dockerfile")).unwrap();
        std::os::unix::fs::symlink("docker/Dockerfile", root.join("inside")).unwrap();

        assert!(confine_to(&root, "docker/Dockerfile").is_ok());
        assert!(confine_to(&root, "inside").is_ok());
        for path in [
            "/etc/passwd",
            "../secret",
            "docker/../../secret",
            "Dockerfile",
        ] {
            let error = confine_to(&root, path).unwrap_err().to_string();
            assert!(error.contains("outside repository"), "{path}: {error}");
        }
        assert!(confine_to(&root, "missing").is_err());
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn closes_files_and_directories_left_open() {
        let dir = std::env::temp_dir().join(format!("norix-fsutil-{}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        fs::set_permissions(&dir, Permissions::from_mode(0o755)).unwrap();
        let file = dir.join("key");
        fs::write(&file, "a longer old value").unwrap();
        fs::set_permissions(&file, Permissions::from_mode(0o644)).unwrap();

        create_private_dir(&dir).unwrap();
        assert_eq!(mode(&dir), 0o755);
        private_dir(&dir).unwrap();
        write_private(&file, "new").unwrap();

        assert_eq!((mode(&dir), mode(&file)), (0o700, 0o600));
        assert_eq!(fs::read_to_string(&file).unwrap(), "new");
        fs::remove_dir_all(&dir).unwrap();
    }
}
