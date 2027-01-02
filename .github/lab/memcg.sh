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
try() { # try SIZE EXTRA
  local n ok=0
  for n in 1 2 3 4; do
    sudo rm -f /var/tmp/snap; sync
    out=$(sudo systemd-run --quiet --wait --collect --pipe --unit=t$RANDOM -p MemorySwapMax=0 -p "MemoryMax=$(($1 + $2))M" python3 /tmp/w.py "$1" /var/tmp/snap 2>&1) && ok=$((ok+1))
    printf '%s; ' "$out"
  done
  echo; echo "== $1 MB and $2 more: $ok of 4"
}
(while :; do dd if=/dev/zero of=/var/tmp/noise bs=1M count=3000 conv=fsync 2>/dev/null; done) & noise=$!
for extra in 256 384 512 640; do try 1000 $extra; done
for extra in 384 640; do try 5000 $extra; done
for extra in 256 640; do try 250 $extra; done
kill $noise
