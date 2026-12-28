#!/bin/bash
# Two home networks that can't reach each other, each behind its own router, on one Linux machine (root; iproute2, iptables).
#   phone (192.168.10.2) - router A (203.0.113.10) - "internet" (203.0.113.1) - router B (203.0.113.20) - PC (192.168.20.2)
# With IPV6=1 both homes also have IPv6: no address translation, but the routers still drop what nobody asked for.
# nat.sh up [A] [B]: how each router picks its outside port: cone (keeps it, as most homes) or random (a new one for each
# destination: "symmetric", as many mobile networks). nat.sh down removes everything.
down() { for n in phone ra rb pc; do ip netns del p2s-$n 2>/dev/null; done; ip link del p2s-net 2>/dev/null; }
router() { # name, outside address, inside network, how
  local r=p2s-$1 h=p2s-$5
  ip netns add $r; ip netns add $h
  ip link add wan netns $r type veth peer name p2s-$1w; ip link set p2s-$1w master p2s-net up
  ip link add lan netns $r type veth peer name eth0 netns $h
  ip -n $r addr add $2/24 dev wan; ip -n $r addr add $3.1/24 dev lan; ip -n $h addr add $3.2/24 dev eth0
  for i in lo wan lan; do ip -n $r link set $i up; done; for i in lo eth0; do ip -n $h link set $i up; done
  ip -n $h route add default via $3.1
  ip netns exec $r sysctl -qw net.ipv4.ip_forward=1
  ip netns exec $r iptables -t nat -A POSTROUTING -o wan -j MASQUERADE $([ "$4" = random ] && echo --random-fully)
  ip netns exec $r iptables -A INPUT -i wan -m conntrack ! --ctstate ESTABLISHED,RELATED -j DROP
  ip netns exec $r iptables -A FORWARD -i wan -m conntrack ! --ctstate ESTABLISHED,RELATED -j DROP
  [ "$IPV6" ] || return 0
  ip netns exec $r sysctl -qw net.ipv6.conf.all.forwarding=1
  ip -n $r addr add 2001:db8:ff::${2##*.}/64 dev wan nodad; ip -n $r addr add 2001:db8:${3##*.}::1/64 dev lan nodad
  ip -n $h addr add 2001:db8:${3##*.}::2/64 dev eth0 nodad; ip -n $h route add default via 2001:db8:${3##*.}::1
  ip -n $r route add default via 2001:db8:ff::1; ip route add 2001:db8:${3##*.}::/64 via 2001:db8:ff::${2##*.}
  ip netns exec $r ip6tables -A FORWARD -i wan -m conntrack ! --ctstate ESTABLISHED,RELATED -j DROP
}
down; [ "$1" = up ] || exit 0
set -e
ip link add p2s-net type bridge; ip addr add 203.0.113.1/24 dev p2s-net; ip link set p2s-net up
if [ "$IPV6" ]; then sysctl -qw net.ipv6.conf.all.forwarding=1; ip addr add 2001:db8:ff::1/64 dev p2s-net nodad; fi
router ra 203.0.113.10 192.168.10 "${2:-cone}" phone
router rb 203.0.113.20 192.168.20 "${3:-cone}" pc
