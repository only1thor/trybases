# Spike 0: kernel features needed by the in-guest runtime.
. /mnt/r/spikes/guest/lib.sh
set -u
t0=$(date +%s)
apk_offline; echo "apk: $(( $(date +%s) - t0 ))s"
check "iproute2 present" ip -V
check "netns add" sh -c 'ip netns add s1 && ip netns add s2'
check "bridge" sh -c 'ip link add br0 type bridge && ip addr add 10.0.3.1/24 dev br0 && ip link set br0 up'
for n in 1 2; do
  check "veth s$n" sh -c "ip link add v$n type veth peer name eth0 netns s$n && ip link set v$n master br0 up && ip -n s$n addr add 10.0.3.$((n+1))/24 dev eth0 && ip -n s$n link set eth0 up && ip -n s$n link set lo up && ip -n s$n route add default via 10.0.3.1"
done
check "nft masquerade" sh -c 'nft add table ip nat && nft add chain ip nat post "{ type nat hook postrouting priority 100; }" && nft add rule ip nat post ip saddr 10.0.3.0/24 oifname != br0 masquerade'
check "iptables masquerade" iptables -t nat -A POSTROUTING -s 10.0.3.0/24 ! -o br0 -j MASQUERADE
check "ip_forward" sh -c 'echo 1 > /proc/sys/net/ipv4/ip_forward'
# overlay rootfs from minirootfs
mkdir -p /srv && mount -t tmpfs -o size=512m tmpfs /srv && mkdir -p /srv/lower /srv/s1/up /srv/s1/work /srv/s1/root
tar xzf /mnt/r/vendor/alpine/alpine-minirootfs-aarch64.tar.gz -C /srv/lower
check "overlay mount" mount -t overlay overlay -o lowerdir=/srv/lower,upperdir=/srv/s1/up,workdir=/srv/s1/work /srv/s1/root
check "chroot overlay" chroot /srv/s1/root /bin/sh -c 'cat /etc/alpine-release'
# two servers on :3000 in separate netns
mkdir -p /tmp/w1 /tmp/w2; echo one > /tmp/w1/index.html; echo two > /tmp/w2/index.html
ip netns exec s1 busybox-extras httpd -p 3000 -h /tmp/w1
ip netns exec s2 busybox-extras httpd -p 3000 -h /tmp/w2
sleep 1
check "s1 reachable :3000" sh -c 'test "$(curl -s -m 5 http://10.0.3.2:3000/)" = one'
check "s2 reachable :3000" sh -c 'test "$(curl -s -m 5 http://10.0.3.3:3000/)" = two'
check "s1 -> s2 via bridge" sh -c 'test "$(ip netns exec s1 curl -s -m 5 http://10.0.3.3:3000/)" = two'
check "bwrap in netns+overlay" sh -c 'ip netns exec s1 bwrap --bind /srv/s1/root / --proc /proc --dev /dev --tmpfs /tmp --unshare-pid --unshare-uts --unshare-ipc --hostname s1 /bin/sh -c "hostname; ls /etc/alpine-release"'
check "unshare -U user ns" unshare -U -r id
check "cgroup v2" sh -c 'mount | grep -q cgroup2 || mount -t cgroup2 none /sys/fs/cgroup; ls /sys/fs/cgroup/cgroup.controllers && cat /sys/fs/cgroup/cgroup.controllers'
check "crun" crun --version
echo "total: $(( $(date +%s) - t0 ))s"
