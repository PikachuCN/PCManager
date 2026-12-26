package liteui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

func (c *Controller) view(ctx *ui.Context) {
	snap := c.snapshot()
	dark := snap.theme != "light"
	vibrancy := ctx.Vibrancy()
	theme, p := BuildTheme(dark, vibrancy)
	ctx.SetTheme(theme)

	now := c.now()
	toastVisible := snap.toastText != "" && now.Before(snap.toastUntil)
	if toastVisible {
		if rem := snap.toastUntil.Sub(now); rem > 0 {
			ctx.After(rem)
		}
	}

	root := ui.Column(ctx).Fill().TextColor(p.TextPrimary)
	if p.RootBg != ui.Transparent {
		root.Background(p.RootBg)
	}

	root.Children(func() {
		c.renderTitleBar(ctx, snap, p)

		// 宽屏双栏主布局：左侧固定 192px 导航与守护状态栏 + 右侧主内容区
		ui.Row(ctx).
			Grow(1).
			MinHeight(0).
			FillWidth().
			Children(func() {
				c.renderSidebar(ctx, snap, p)

				ui.Column(ctx).
					Grow(1).
					MinWidth(0).
					FillHeight().
					Children(func() {
						if snap.activeNav == NavHome {
							c.renderHomeContent(ctx, snap, p)
						} else {
							c.renderToolContent(ctx, snap, p)
						}
					})
			})
	})

	if toastVisible {
		c.renderToastOverlay(ctx, snap, p)
	}
}

func (c *Controller) renderTitleBar(ctx *ui.Context, snap viewSnapshot, p Palette) {
	bar := ctx.TitleBar()
	barH := bar.Height
	if barH < 38 {
		barH = 38
	}
	leftPad := bar.Left
	if leftPad < 14 {
		leftPad = 14
	}
	rightPad := bar.Right
	if rightPad < 12 {
		rightPad = 12
	}

	st := snap.status
	dotColor := p.TextMuted
	connBadge := "离线"
	connBg := p.InsetBg
	connBorder := p.Border
	connCol := p.TextMuted
	if st.Online {
		dotColor = p.Emerald
		connBadge = "在线"
		if st.RTTMs > 0 {
			connBadge = fmt.Sprintf("在线 · %d ms", st.RTTMs)
		}
		connBg = p.EmeraldBg
		connBorder = p.EmeraldBorder
		connCol = p.Emerald
	} else if st.Connecting {
		dotColor = p.Amber
		connBadge = "重连中"
		connBg = p.AmberBg
		connBorder = p.AmberBorder
		connCol = p.Amber
	}

	ui.Row(ctx).
		Height(barH).
		FillWidth().
		Padding(0, rightPad, 0, leftPad).
		Gap(7).
		AlignItems(ui.Center).
		BorderColor(p.Border).
		BorderWidth(0, 0, 1, 0).
		Children(func() {
			// 可拖拽标题区：品牌状态圆点 + 名称 + 服务守护状态胶囊
			ui.Row(ctx).
				Grow(1).
				MinWidth(0).
				FillHeight().
				Gap(8).
				AlignItems(ui.Center).
				DragWindow().
				Children(func() {
					ui.Box(ctx).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)

					ui.Text(ctx, EffectiveBrandName(st.BrandName)).
						FontSize(13).
						FontWeight(600).
						TextColor(p.TextPrimary).
						SingleLine()

					svcText := "未安装服务"
					svcBg := p.AmberBg
					svcBorder := p.AmberBorder
					svcCol := p.Amber
					if st.ServiceInstalled {
						svcText = "服务守护中"
						svcBg = p.EmeraldBg
						svcBorder = p.EmeraldBorder
						svcCol = p.Emerald
					}
					ui.Box(ctx).
						Padding(2, 7).
						Radius(5).
						Background(svcBg).
						Border(1, svcBorder).
						Shrink(0).
						Children(func() {
							ui.Text(ctx, svcText).FontSize(10.5).FontWeight(600).TextColor(svcCol).SingleLine()
						})

					ui.Spacer(ctx)
				})

			// 隧道连接状态与 RTT 胶囊
			ui.Row(ctx).
				Height(24).
				PaddingX(8).
				Gap(5).
				Radius(12).
				Background(connBg).
				Border(1, connBorder).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Box(ctx).Size(6, 6).Radius(3).Background(connCol)
					ui.Text(ctx, connBadge).FontSize(10.5).FontWeight(600).TextColor(connCol).SingleLine()
				})

			// 深浅主题切换按钮
			themeIcon := iconSun
			themeTip := "切换为浅色主题"
			if !p.Dark {
				themeIcon = iconMoon
				themeTip = "切换为深色主题"
			}
			themeBtn := ui.ButtonBase(ctx).
				Size(26, 24).
				Radius(6).
				Border(1, p.Border).
				Background(p.InsetBg).
				Cursor(ui.CursorPointer).
				Label("切换深浅主题").
				Tooltip(themeTip)
			if themeBtn.Hovered() {
				themeBtn.Background(p.InsetBgHover)
			}
			themeBtn.Children(func() {
				ui.Icon(ctx, themeIcon).Size(13, 13).TextColor(p.TextSecondary)
			})
			if themeBtn.Clicked() {
				c.triggerToggleTheme()
			}

			// 最小化到托盘按钮
			minBtn := ui.ButtonBase(ctx).
				Size(26, 24).
				Radius(6).
				Border(1, p.Border).
				Background(p.InsetBg).
				Cursor(ui.CursorPointer).
				Label("最小化到托盘").
				Tooltip("隐藏到系统托盘并释放窗口内存")
			if minBtn.Hovered() {
				minBtn.Background(p.InsetBgHover)
			}
			minBtn.Children(func() {
				ui.Icon(ctx, iconMinimize).Size(12, 12).TextColor(p.TextSecondary)
			})
			if minBtn.Clicked() {
				c.triggerMinimize()
			}
		})
}

func (c *Controller) renderSidebar(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.status
	locked := st.ServiceInstalled && !snap.toolboxUnlocked

	ui.Column(ctx).
		Width(192).
		Shrink(0).
		FillHeight().
		Padding(12, 10, 12, 10).
		Gap(4).
		BorderColor(p.Border).
		BorderWidth(0, 1, 0, 0).
		Children(func() {
			ui.Text(ctx, "系统概览").
				FontSize(10).
				FontWeight(600).
				TextColor(p.TextMuted).
				Padding(0, 8, 2, 8)

			c.renderNavItem(ctx, p, snap.activeNav, NavHome, "本机概览与配置", iconMonitor, false)

			ui.Row(ctx).
				FillWidth().
				Padding(10, 8, 2, 8).
				AlignItems(ui.Center).
				Gap(5).
				Children(func() {
					ui.Text(ctx, "IT 运维工具").
						FontSize(10).
						FontWeight(600).
						TextColor(p.TextMuted)
					ui.Spacer(ctx)
					if locked {
						ui.Icon(ctx, iconLock).Size(10, 10).TextColor(p.TextMuted)
					}
				})

			c.renderNavItem(ctx, p, snap.activeNav, NavBackup, "备份与还原", iconHardDrive, locked)
			c.renderNavItem(ctx, p, snap.activeNav, NavMigration, "目录迁移", iconFolder, locked)
			c.renderNavItem(ctx, p, snap.activeNav, NavActivation, "系统激活", iconShield, locked)
			c.renderNavItem(ctx, p, snap.activeNav, NavNetDiag, "网络诊断", iconActivity, locked)
			c.renderNavItem(ctx, p, snap.activeNav, NavServer, "服务器配置", iconServer, locked)

			ui.Spacer(ctx)

			// 左侧底部：版本摘要 + 未安装服务态「一键安装后台服务」引导卡
			ui.Column(ctx).
				FillWidth().
				Padding(10).
				Gap(7).
				Radius(9).
				Background(p.CardBg).
				Border(1, p.Border).
				Children(func() {
					ver := nonEmpty(st.Version, "dev")
					ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(ctx, "客户端版本").FontSize(10).TextColor(p.TextMuted)
						ui.Spacer(ctx)
						ui.Text(ctx, ver).FontSize(10.5).FontWeight(600).TextColor(p.TextSecondary).SingleLine()
					})

					if st.ServiceInstalled {
						ui.Row(ctx).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Box(ctx).Size(6, 6).Radius(3).Background(p.Emerald).Shrink(0)
							ui.Text(ctx, "系统服务守护运行中").FontSize(10.5).FontWeight(500).TextColor(p.Emerald).SingleLine().Ellipsis("...")
						})
					} else {
						ui.Text(ctx, "安装为系统服务可实现开机自启与无人值守保活").
							FontSize(10).
							TextColor(p.TextMuted)

						installBusy := snap.busyAction == "install-svc"
						instBtn := ui.ButtonBase(ctx).
							FillWidth().
							Height(30).
							Radius(7).
							Gap(5).
							Background(p.AccentBg).
							Border(1, p.AccentBorder).
							Cursor(ui.CursorPointer).
							Disabled(installBusy).
							Label("一键安装后台服务")
						if instBtn.Hovered() && !installBusy {
							instBtn.Border(1, p.Accent)
						}
						btnText := "一键安装后台服务"
						if installBusy {
							btnText = "安装服务中..."
						}
						instBtn.Children(func() {
							ui.Icon(ctx, iconInstallService).Size(12, 12).TextColor(p.Accent)
							ui.Text(ctx, btnText).FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
						})
						if instBtn.Clicked() {
							c.triggerInstallService()
						}
					}
				})
		})
}

func (c *Controller) renderNavItem(ctx *ui.Context, p Palette, current, target NavSection, title string, icon *ui.SVG, locked bool) {
	active := current == target
	bg := ui.Transparent
	border := ui.Transparent
	txtCol := p.TextSecondary
	iconCol := p.TextMuted
	weight := 500
	if active {
		bg = p.RowSelected
		border = p.AccentBorder
		txtCol = p.Accent
		iconCol = p.Accent
		weight = 600
	}

	btn := ui.ButtonBase(ctx).
		FillWidth().
		Height(32).
		PaddingX(9).
		Gap(8).
		Radius(7).
		Background(bg).
		Border(1, border).
		Justify(ui.Start).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Label("导航-" + title)
	if btn.Hovered() && !active {
		btn.Background(p.InsetBg)
	}
	btn.Children(func() {
		ui.Icon(ctx, icon).Size(13, 13).TextColor(iconCol).Shrink(0)
		ui.Text(ctx, title).FontSize(11.5).FontWeight(weight).TextColor(txtCol).SingleLine().Grow(1).MinWidth(0)
		if locked {
			ui.Box(ctx).Size(4, 4).Radius(2).Background(p.TextMuted).Shrink(0)
		}
	})
	if btn.Clicked() {
		c.SelectNav(target)
	}
}

func (c *Controller) renderHomeContent(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(12, 14, 12, 14).
		Gap(10).
		Children(func() {
			c.renderOverviewTopBar(ctx, snap, p)

			// 主看板双栏内容区：左栏整机核心硬件配置单 + 右栏实时资源水表/全盘分区明细/微信归档摘要
			ui.Row(ctx).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Gap(10).
				Children(func() {
					c.renderHardwareSpecSheetCard(ctx, snap, p)

					ui.Column(ctx).
						Grow(9).
						MinWidth(0).
						FillHeight().
						Gap(10).
						Children(func() {
							c.renderRealtimeResourceCard(ctx, snap, p)
							c.renderDiskPartitionsCard(ctx, snap, p)
							c.renderArchiveCard(ctx, snap, p)
						})
				})
		})
}

func (c *Controller) renderOverviewTopBar(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.status
	host := nonEmpty(st.Hostname, nonEmpty(st.Profile.Hostname, "本机工作站"))
	asset := nonEmpty(st.MCMSAssetCode, "未绑定资产号")
	serverLabel := nonEmpty(st.ServerURL, "未配置服务端")
	syncBusy := snap.busyAction == "sync"
	updBusy := snap.busyAction == "update"

	ui.Column(ctx).
		FillWidth().
		Padding(10, 14).
		Gap(5).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(ctx).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(ctx).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(ctx, host).FontSize(15).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
						ui.Box(ctx).Padding(1, 6).Radius(4).Background(p.InsetBg).Border(1, p.Border).Shrink(0).Children(func() {
							ui.Text(ctx, "资产号 "+asset).FontSize(10.5).FontWeight(500).TextColor(p.TextSecondary).SingleLine()
						})
						if strings.TrimSpace(st.GroupName) != "" {
							ui.Text(ctx, st.GroupName).FontSize(11).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
						}
					})
					ui.Text(ctx, "接入服务端："+serverLabel).
						FontSize(10.5).
						TextColor(p.TextMuted).
						SingleLine().
						Ellipsis("...")
				})

				// 右侧快捷操作按钮组
				ui.Row(ctx).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					copyBtn := ui.ButtonBase(ctx).
						Height(30).
						PaddingX(10).
						Radius(7).
						Gap(5).
						Background(p.AccentBg).
						Border(1, p.AccentBorder).
						Cursor(ui.CursorPointer).
						Label("一键复制配置单")
					if copyBtn.Hovered() {
						copyBtn.Border(1, p.Accent)
					}
					copyBtn.Children(func() {
						ui.Icon(ctx, iconCopy).Size(12, 12).TextColor(p.Accent)
						ui.Text(ctx, "一键复制配置单").FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if copyBtn.Clicked() {
						c.triggerCopyDiagnosticSummary()
					}

					syncBtn := ui.ButtonBase(ctx).
						Height(30).
						PaddingX(10).
						Radius(7).
						Gap(5).
						Background(p.InsetBg).
						Border(1, p.BorderStrong).
						Cursor(ui.CursorPointer).
						Disabled(syncBusy).
						Label("立即同步")
					if syncBtn.Hovered() && !syncBusy {
						syncBtn.Background(p.InsetBgHover)
					}
					syncLabel := "立即同步"
					if syncBusy {
						syncLabel = "同步中..."
					}
					syncBtn.Children(func() {
						ui.Icon(ctx, iconRefresh).Size(12, 12).TextColor(p.TextSecondary)
						ui.Text(ctx, syncLabel).FontSize(11).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
					})
					if syncBtn.Clicked() {
						c.triggerSyncNow()
					}

					updBtn := ui.ButtonBase(ctx).
						Height(30).
						PaddingX(10).
						Radius(7).
						Gap(5).
						Background(p.InsetBg).
						Border(1, p.BorderStrong).
						Cursor(ui.CursorPointer).
						Disabled(updBusy).
						Label("检查更新")
					if updBtn.Hovered() && !updBusy {
						updBtn.Background(p.InsetBgHover)
					}
					updLabel := "检查更新"
					if updBusy {
						updLabel = "检查中..."
					}
					updBtn.Children(func() {
						ui.Icon(ctx, iconDownload).Size(12, 12).TextColor(p.TextSecondary)
						ui.Text(ctx, updLabel).FontSize(11).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
					})
					if updBtn.Clicked() {
						c.triggerCheckUpdate()
					}
				})
			})

			if st.LastError != "" && !st.Online {
				ui.Text(ctx, "最近连接提示："+st.LastError).
					FontSize(10.5).
					TextColor(p.Amber).
					SingleLine().
					Ellipsis("...")
			}
		})
}

func (c *Controller) renderHardwareSpecSheetCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.status
	prof := st.Profile
	m := st.Metrics

	threads := prof.LogicalCPUs
	if threads <= 0 {
		threads = prof.CPUCores
	}
	cpuVal := nonEmpty(prof.CPUModel, "未知处理器")
	if threads > 0 {
		cpuVal = fmt.Sprintf("%s (%d 线程)", cpuVal, threads)
	}

	boardVal := formatMachineBoardLine(prof)
	snVal := nonEmpty(prof.SerialNumber, "--")
	uuidShort := nonEmpty(st.HardwareUUID, prof.HardwareUUID)
	if len(uuidShort) > 13 {
		uuidShort = uuidShort[:13] + "..."
	}
	if uuidShort != "" {
		snVal = fmt.Sprintf("%s  ·  UUID %s", snVal, uuidShort)
	}

	gpuVal := "未检测到独立/集成显卡信息"
	if len(prof.GPUModels) > 0 {
		gpuVal = strings.Join(prof.GPUModels, " + ")
	}

	memTotal := m.MemoryTotalGB
	if memTotal <= 0 && prof.TotalMemoryMB > 0 {
		memTotal = float64(prof.TotalMemoryMB) / 1024.0
	}
	memVal := fmt.Sprintf("%s (已用 %s · %s)", FormatGB(memTotal), FormatGB(m.MemoryUsedGB), FormatPercent(m.MemoryPercent))

	osVal := nonEmpty(prof.OSVersion, "Windows")
	if prof.Arch != "" {
		osVal += " (" + prof.Arch + ")"
	}

	userUptimeVal := fmt.Sprintf("%s  ·  已开机 %s", nonEmpty(prof.Username, "--"), sysinfo.FormatUptime(m.UptimeSeconds))

	localIP := nonEmpty(m.LocalIP, nonEmpty(prof.LocalIP, "--"))
	netParts := []string{localIP}
	if prof.MACAddress != "" {
		netParts = append(netParts, prof.MACAddress)
	}
	if prof.NetworkAdapter != "" {
		netParts = append(netParts, prof.NetworkAdapter)
	}
	if st.PublicIP != "" {
		netParts = append(netParts, "出口 "+st.PublicIP)
	}
	netVal := strings.Join(netParts, " · ")

	rows := []struct {
		label string
		value string
	}{
		{"处理器", cpuVal},
		{"整机 / 主板", boardVal},
		{"序列号 SN", snVal},
		{"显卡 GPU", gpuVal},
		{"物理内存", memVal},
		{"操作系统", osVal},
		{"用户 / 运行", userUptimeVal},
		{"网络接口", netVal},
	}

	ui.Column(ctx).
		Grow(11).
		MinWidth(0).
		FillHeight().
		Padding(12, 14).
		Gap(8).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(ctx, "整机核心硬件配置单").FontSize(12.5).FontWeight(600).TextColor(p.TextPrimary)
				ui.Spacer(ctx)
				ui.Text(ctx, "悬停条目可看全称").FontSize(10).TextColor(p.TextMuted)
			})

			ui.Column(ctx).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Radius(8).
				Background(p.InsetBg).
				Border(1, p.Border).
				Children(func() {
					for i, item := range rows {
						row := ui.Row(ctx).
							Grow(1).
							MinHeight(34).
							FillWidth().
							Padding(0, 10).
							Gap(10).
							AlignItems(ui.Center).
							Tooltip(item.label + "：" + item.value)
						if i < len(rows)-1 {
							row.BorderColor(p.Border).BorderWidth(0, 0, 1, 0)
						}
						row.Children(func() {
							ui.Text(ctx, item.label).
								Width(72).
								Shrink(0).
								FontSize(11).
								FontWeight(500).
								TextColor(p.TextMuted).
								SingleLine()
							ui.Text(ctx, item.value).
								Grow(1).
								MinWidth(0).
								FontSize(11.5).
								FontWeight(500).
								TextColor(p.TextPrimary).
								SingleLine().
								Ellipsis("...")
						})
					}
				})
		})
}

func formatMachineBoardLine(prof sysinfo.HardwareProfile) string {
	var machineParts []string
	if strings.TrimSpace(prof.Manufacturer) != "" {
		machineParts = append(machineParts, strings.TrimSpace(prof.Manufacturer))
	}
	if strings.TrimSpace(prof.ProductModel) != "" {
		machineParts = append(machineParts, strings.TrimSpace(prof.ProductModel))
	}
	machine := strings.Join(machineParts, " ")

	var boardParts []string
	if strings.TrimSpace(prof.BoardVendor) != "" {
		boardParts = append(boardParts, strings.TrimSpace(prof.BoardVendor))
	}
	if strings.TrimSpace(prof.BoardModel) != "" {
		boardParts = append(boardParts, strings.TrimSpace(prof.BoardModel))
	}
	board := strings.Join(boardParts, " ")

	out := "未知主板"
	switch {
	case machine != "" && board != "" && !strings.EqualFold(machine, board):
		out = machine + " / " + board
	case machine != "":
		out = machine
	case board != "":
		out = board
	}
	if strings.TrimSpace(prof.BIOSVersion) != "" {
		out += " · BIOS " + strings.TrimSpace(prof.BIOSVersion)
	}
	return out
}

func (c *Controller) renderRealtimeResourceCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	m := snap.status.Metrics
	localIP := nonEmpty(m.LocalIP, nonEmpty(snap.status.Profile.LocalIP, "--"))

	ui.Column(ctx).
		FillWidth().
		Padding(11, 13).
		Gap(8).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(ctx, "实时资源占用").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Spacer(ctx)
				ui.Text(ctx, "内网 "+localIP).FontSize(10.5).TextColor(p.TextMuted).SingleLine()
			})

			c.renderMeterBar(ctx, p, "处理器 CPU", m.CPUPercent, FormatPercent(m.CPUPercent), 70, 85)
			memDetail := fmt.Sprintf("%s / %s (%s)", FormatGB(m.MemoryUsedGB), FormatGB(m.MemoryTotalGB), FormatPercent(m.MemoryPercent))
			c.renderMeterBar(ctx, p, "物理内存", m.MemoryPercent, memDetail, 75, 90)
		})
}

func (c *Controller) renderDiskPartitionsCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	m := snap.status.Metrics
	disks := m.Disks
	if len(disks) == 0 && m.DiskCTotalGB > 0 {
		disks = []sysinfo.DiskVolume{
			{
				Drive:       `C:\`,
				Label:       "系统盘",
				FileSystem:  "NTFS",
				TotalGB:     m.DiskCTotalGB,
				FreeGB:      m.DiskCFreeGB,
				UsedGB:      m.DiskCUsedGB,
				UsedPercent: m.DiskCPercent,
			},
		}
	}

	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(11, 13).
		Gap(8).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(ctx, "磁盘分区与剩余空间").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Spacer(ctx)
				ui.Text(ctx, fmt.Sprintf("共 %d 个分区", len(disks))).FontSize(10.5).TextColor(p.TextMuted).SingleLine()
			})

			if len(disks) == 0 {
				ui.Text(ctx, "未检测到本地逻辑磁盘分区").FontSize(11).TextColor(p.TextMuted)
				return
			}

			ui.Scroll(ctx).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Gap(8).
				Children(func() {
					for _, d := range disks {
						title := strings.TrimSuffix(d.Drive, `\`)
						if strings.TrimSpace(d.Label) != "" {
							title += " " + strings.TrimSpace(d.Label)
						}
						if strings.TrimSpace(d.FileSystem) != "" {
							title += " (" + strings.TrimSpace(d.FileSystem) + ")"
						}
						detail := fmt.Sprintf("可用 %s / %s (%s)", FormatGB(d.FreeGB), FormatGB(d.TotalGB), FormatPercent(d.UsedPercent))
						c.renderMeterBar(ctx, p, title, d.UsedPercent, detail, 80, 90)
					}
				})
		})
}

func (c *Controller) renderMeterBar(ctx *ui.Context, p Palette, label string, pct float64, detail string, warnThreshold, critThreshold float64) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	fillCol := p.Emerald
	detailCol := p.TextMuted
	if pct >= critThreshold {
		fillCol = p.Rose
		detailCol = p.Rose
	} else if pct >= warnThreshold {
		fillCol = p.Amber
		detailCol = p.Amber
	}
	ratio := float32(pct / 100.0)

	ui.Column(ctx).FillWidth().Gap(4).Children(func() {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(ctx, label).FontSize(11).FontWeight(500).TextColor(p.TextSecondary).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
			ui.Text(ctx, detail).FontSize(10.5).FontWeight(500).TextColor(detailCol).SingleLine().Shrink(0)
		})
		ui.Box(ctx).
			FillWidth().
			Height(6).
			Radius(3).
			Background(p.InsetBg).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				fw := r.W * ratio
				if fw < 3 && ratio > 0 {
					fw = 3
				}
				if fw > 0 {
					pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: fw, H: r.H}, fillCol, 3)
				}
			})
	})
}

func (c *Controller) renderArchiveCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	wx := snap.status.WeChat
	installDesc := "未检测到微信数据目录"
	if len(wx.DetectedInstalls) > 0 {
		names := make([]string, 0, len(wx.DetectedInstalls))
		for _, ins := range wx.DetectedInstalls {
			names = append(names, ins.DisplayName)
		}
		installDesc = strings.Join(names, " / ")
	}
	syncDesc := "待服务端按需同步"
	if wx.SyncedAccounts > 0 {
		syncDesc = fmt.Sprintf("已归档 %d 账号 · %d 联系人", wx.SyncedAccounts, wx.SyncedContacts)
	}
	if wx.LastSyncAt != "" {
		syncDesc += " (" + wx.LastSyncAt + ")"
	}

	ui.Row(ctx).
		FillWidth().
		Padding(9, 13).
		Gap(10).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		AlignItems(ui.Center).
		Children(func() {
			ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(ctx, "办公微信只读归档").FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary)
				ui.Text(ctx, installDesc).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
			})
			ui.Text(ctx, syncDesc).FontSize(10.5).FontWeight(500).TextColor(p.TextSecondary).SingleLine().Shrink(0)
		})
}

func (c *Controller) renderToastOverlay(ctx *ui.Context, snap viewSnapshot, p Palette) {
	// 使用不透明高对比胶囊底色，避免浮层提示与下方文字透叠发花
	bg := ui.Hex("#18181D")
	if !p.Dark {
		bg = ui.Hex("#FFFFFF")
	}
	border := p.BorderStrong
	txtCol := p.TextPrimary
	dotCol := p.Accent
	switch snap.toastTone {
	case ToastSuccess:
		border = p.EmeraldBorder
		txtCol = p.Emerald
		dotCol = p.Emerald
	case ToastWarning:
		border = p.AmberBorder
		txtCol = p.Amber
		dotCol = p.Amber
	case ToastError:
		border = p.RoseBorder
		txtCol = p.Rose
		dotCol = p.Rose
	}

	ui.Overlay(ctx, func() {
		ui.Row(ctx).
			Absolute().
			Left(208).
			Right(16).
			Bottom(14).
			Justify(ui.Center).
			IgnoreInput(true).
			Children(func() {
				ui.Row(ctx).
					Padding(7, 14).
					Gap(7).
					Radius(8).
					Background(bg).
					Border(1, border).
					AlignItems(ui.Center).
					Children(func() {
						ui.Box(ctx).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
						ui.Text(ctx, snap.toastText).FontSize(11.5).FontWeight(500).TextColor(txtCol).SingleLine().Ellipsis("...")
					})
			})
	})
}
