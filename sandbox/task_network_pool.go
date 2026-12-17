package sandbox

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
)

// taskSubnetPool divides one private IPv4 prefix into fixed-size per-task
// subnets. A /29 leaves one gateway plus enough addresses for the worker and
// egress proxy without consuming a Docker default-pool /16 per task.
type taskSubnetPool struct {
	prefix     netip.Prefix
	subnetBits int
	capacity   int
	start      uint64
	slotSize   uint64
}

func newTaskSubnetPool(cidr string, subnetBits int) (*taskSubnetPool, error) {
	cidr = strings.TrimSpace(cidr)
	if cidr == "" {
		cidr = DefaultTaskSubnetPool
	}
	if strings.EqualFold(cidr, "off") {
		return nil, nil
	}
	if subnetBits == 0 {
		subnetBits = DefaultTaskSubnetBits
	}
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil, fmt.Errorf("invalid task subnet pool %q: %w", cidr, err)
	}
	if !prefix.Addr().Is4() {
		return nil, fmt.Errorf("task subnet pool %q must be IPv4", cidr)
	}
	prefix = prefix.Masked()
	if subnetBits > 29 {
		return nil, fmt.Errorf("task subnet bits /%d leaves no room for a gateway, worker and proxy (maximum /29)", subnetBits)
	}
	if subnetBits < prefix.Bits() {
		return nil, fmt.Errorf("task subnet bits /%d cannot be larger than pool %s", subnetBits, prefix)
	}
	diff := subnetBits - prefix.Bits()
	if diff > 16 {
		return nil, fmt.Errorf(
			"task subnet pool %s with /%d subnets exceeds the %d-network safety limit",
			prefix, subnetBits, MaxTaskSubnetCapacity,
		)
	}
	capacity := 1 << diff
	if capacity > MaxTaskSubnetCapacity {
		return nil, fmt.Errorf("task subnet capacity %d exceeds %d", capacity, MaxTaskSubnetCapacity)
	}
	return &taskSubnetPool{
		prefix:     prefix,
		subnetBits: subnetBits,
		capacity:   capacity,
		start:      uint64(ipv4Uint32(prefix.Addr())),
		slotSize:   1 << (32 - subnetBits),
	}, nil
}

func ipv4Uint32(addr netip.Addr) uint32 {
	raw := addr.As4()
	return binary.BigEndian.Uint32(raw[:])
}

func uint32IPv4(v uint32) netip.Addr {
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], v)
	return netip.AddrFrom4(raw)
}

func (p *taskSubnetPool) occupied(prefixes []netip.Prefix) []bool {
	occupied := make([]bool, p.capacity)
	poolEnd := p.start + uint64(p.capacity)*p.slotSize - 1
	for _, prefix := range prefixes {
		if !prefix.IsValid() || !prefix.Addr().Is4() {
			continue
		}
		prefix = prefix.Masked()
		prefixStart := uint64(ipv4Uint32(prefix.Addr()))
		prefixEnd := prefixStart + (uint64(1) << (32 - prefix.Bits())) - 1
		if prefixEnd < p.start || prefixStart > poolEnd {
			continue
		}
		lo := max(prefixStart, p.start)
		hi := min(prefixEnd, poolEnd)
		first := (lo - p.start) / p.slotSize
		last := (hi - p.start) / p.slotSize
		for i := first; i <= last; i++ {
			occupied[i] = true
		}
	}
	return occupied
}

func (p *taskSubnetPool) nextFree(occupied []bool) (netip.Prefix, netip.Addr, bool) {
	for i, used := range occupied {
		if used {
			continue
		}
		subnetStart := p.start + uint64(i)*p.slotSize
		return netip.PrefixFrom(uint32IPv4(uint32(subnetStart)), p.subnetBits),
			uint32IPv4(uint32(subnetStart + 1)), true
	}
	return netip.Prefix{}, netip.Addr{}, false
}

func (p *taskSubnetPool) status(occupied []bool) TaskNetworkPoolStatus {
	used := 0
	for _, slot := range occupied {
		if slot {
			used++
		}
	}
	return TaskNetworkPoolStatus{
		CIDR:       p.prefix.String(),
		SubnetBits: p.subnetBits,
		Capacity:   p.capacity,
		Used:       used,
	}
}

func existingNetworkPrefixes(nets []dockerNetworkSummary) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(nets))
	for _, network := range nets {
		for _, cfg := range network.IPAM.Config {
			subnet := strings.TrimSpace(cfg.Subnet)
			if subnet == "" {
				continue
			}
			if prefix, err := netip.ParsePrefix(subnet); err == nil && prefix.Addr().Is4() {
				prefixes = append(prefixes, prefix.Masked())
			}
		}
	}
	return prefixes
}
