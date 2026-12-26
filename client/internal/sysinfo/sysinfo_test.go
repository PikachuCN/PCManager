package sysinfo

import (
	"regexp"
	"testing"
)

func TestComputeHardwareUUIDDeterministicAndNormalized(t *testing.T) {
	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	u1 := ComputeHardwareUUID("4C4C4544-004A-3210-8051-C4C04F4A3333", "SN-ABC-01", "GenuineIntel-06A1", "A1B2C3D4")
	u2 := ComputeHardwareUUID("  4c4c4544-004a-3210-8051-c4c04f4a3333 ", "sn-abc-01", "GENUINEINTEL-06A1", "a1b2c3d4")
	if u1 != u2 {
		t.Fatalf("相同硬件信息大小写/空白归一化后应生成相同 UUID: %q != %q", u1, u2)
	}
	if !uuidPattern.MatchString(u1) {
		t.Fatalf("HardwareUUID 不符合标准 UUID 格式: %q", u1)
	}

	// OEM 占位字符串应被视为缺失并归一化为空
	p1 := ComputeHardwareUUID("To be filled by O.E.M.", "Default string", "CPU-1", "VOL-1")
	p2 := ComputeHardwareUUID("", "NONE", "CPU-1", "VOL-1")
	if p1 != p2 {
		t.Fatalf("OEM 无效占位符应等价于空值: %q != %q", p1, p2)
	}

	u3 := ComputeHardwareUUID("4C4C4544-004A-3210-8051-C4C04F4A3333", "SN-DIFF-99", "GenuineIntel-06A1", "A1B2C3D4")
	if u1 == u3 {
		t.Fatalf("不同主板序列号不应碰撞为相同 UUID: %q", u1)
	}
}

func TestCollectProfileAndSamplerSmoke(t *testing.T) {
	prof := CollectProfile()
	if prof.HardwareUUID == "" || prof.CPUCores <= 0 || prof.Arch == "" {
		t.Fatalf("CollectProfile 返回字段异常: %+v", prof)
	}
	s := NewSampler()
	m := s.Sample()
	if m.CPUPercent < 0 || m.CPUPercent > 100 {
		t.Fatalf("CPU 采样百分比越界: %v", m.CPUPercent)
	}
	if DecodeConsoleOutput([]byte("OK")) != "OK" {
		t.Fatalf("DecodeConsoleOutput ASCII 解码异常")
	}
}
