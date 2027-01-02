set -uo pipefail
uname -r; df -T / /mnt | cat; cat /sys/fs/cgroup/system.slice/cgroup.subtree_control
cat >/tmp/w.py <<'P'
import mmap,sys,time
size,out=int(sys.argv[1])<<20,sys.argv[2]
m=mmap.mmap(-1,size)
for i in range(0,size,4096): m[i:i+8]=i.to_bytes(8,'little')
t=time.time()
with open(out,'wb',buffering=0) as f:
    at=0
    while at<size: at+=f.write(memoryview(m)[at:at+(128<<20)])
print('wrote in %.1f s'%(time.time()-t),flush=True)
P
try() { # try NAME properties…
  local name=$1 n ok=0; shift
  for n in 1 2 3 4 5 6; do
    sudo rm -f /var/tmp/snap; sync
    out=$(sudo systemd-run --quiet --wait --collect --pipe --unit=t$RANDOM -p MemoryMax=1152M -p MemorySwapMax=0 "$@" python3 /tmp/w.py 1000 /var/tmp/snap 2>&1) && ok=$((ok+1))
    printf '%s; ' "$out"
  done
  echo; echo "== $name: $ok of 6"
}
# A disk as slow as a busy one.
dev=$(findmnt -no SOURCE /var/tmp 2>/dev/null || findmnt -no SOURCE /); echo "$dev"
try now
try io -p IOAccounting=yes
# With another program that writes to the same disk.
(while :; do dd if=/dev/zero of=/var/tmp/noise bs=1M count=3000 conv=fsync 2>/dev/null; done) & noise=$!
try now-busy
try io-busy -p IOAccounting=yes
try high-busy -p MemoryMax=1664M -p MemoryHigh=1152M
try more-busy -p MemoryMax=1664M
kill $noise
sudo dmesg | grep -i "killed process" | tail -20
