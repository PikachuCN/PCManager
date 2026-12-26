package liteui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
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

		if snap.page == PageToolbox {
			c.renderToolboxPage(ctx, snap, p)
		} else {
			c.renderHomePage(ctx, snap, p)
		}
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
	if leftPad < 12 {
		leftPad = 12
	}
	rightPad := bar.Right
	if rightPad < 10 {
		rightPad = 10
	}

	ui.Row(ctx).
		Height(barH).
		FillWidth().
		Padding(0, rightPad, 0, leftPad).
		Gap(6).
		AlignItems(ui.Center).
		BorderColor(p.Border).
		BorderWidth(0, 0, 1, 0).
		Children(func() {
			// 可拖拽标题区：品牌状态圆点 + 名称 + 运行模式标签
			ui.Row(ctx).
				Grow(1).
				MinWidth(0).
				FillHeight().
				Gap(7).
				AlignItems(ui.Center).
				DragWindow().
				Children(func() {
					dotColor := p.TextMuted
					if snap.status.Online {
						dotColor = p.Emerald
					} else if snap.status.Connecting {
						dotColor = p.Amber
					}
					ui.Box(ctx).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)

					ui.Text(ctx, "PCManager").
						FontSize(12.5).
						FontWeight(600).
						TextColor(p.TextPrimary).
						SingleLine()

					modeText := "服务托管"
					modeBg := p.AccentBg
					modeBorder := p.AccentBorder
					modeCol := p.Accent
					if snap.status.PortableMode {
						modeText = "便携模式"
						modeBg = p.AmberBg
						modeBorder = p.AmberBorder
						modeCol = p.Amber
					}
					ui.Box(ctx).
						Padding(2, 6).
						Radius(5).
						Background(modeBg).
						Border(1, modeBorder).
						Shrink(0).
						Children(func() {
							ui.Text(ctx, modeText).FontSize(10).FontWeight(600).TextColor(modeCol).SingleLine()
						})

					ui.Spacer(ctx)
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

func (c *Controller) renderHomePage(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(10, 14, 12, 14).
		Gap(10).
		Children(func() {
			c.renderConnectionCard(ctx, snap, p)
			c.renderHardwareCard(ctx, snap, p)
			c.renderArchiveCard(ctx, snap, p)
			ui.Spacer(ctx)
			c.renderHomeActionBar(ctx, snap, p)
		})
}

func (c *Controller) renderConnectionCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.status
	badgeText := "离线"
	badgeColor := p.TextMuted
	badgeBg := p.InsetBg
	badgeBorder := p.Border
	if st.Online {
		badgeText = "在线"
		badgeColor = p.Emerald
		badgeBg = p.EmeraldBg
		badgeBorder = p.EmeraldBorder
	} else if st.Connecting {
		badgeText = "连接中"
		badgeColor = p.Amber
		badgeBg = p.AmberBg
		badgeBorder = p.AmberBorder
	}

	asset := strings.TrimSpace(st.MCMSAssetCode)
	if asset == "" {
		asset = "未绑定资产号"
	}
	host := strings.TrimSpace(st.Hostname)
	if host == "" {
		host = "本机工作站"
	}
	serverLabel := strings.TrimSpace(st.ServerURL)
	if serverLabel == "" {
		serverLabel = "未配置服务端"
	}
	rttText := "--"
	if st.Online && st.RTTMs > 0 {
		rttText = fmt.Sprintf("%d ms", st.RTTMs)
	}

	ui.Column(ctx).
		FillWidth().
		Padding(12, 14).
		Gap(10).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(ctx, host).FontSize(15).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
					ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(ctx, "资产号："+asset).FontSize(11.5).TextColor(p.TextSecondary).SingleLine()
						if st.GroupName != "" {
							ui.Text(ctx, "·").FontSize(11).TextColor(p.TextMuted)
							ui.Text(ctx, st.GroupName).FontSize(11.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
						}
					})
				})

				ui.Row(ctx).
					Height(24).
					PaddingX(8).
					Gap(5).
					Radius(12).
					Background(badgeBg).
					Border(1, badgeBorder).
					AlignItems(ui.Center).
					Shrink(0).
					Children(func() {
						ui.Box(ctx).Size(6, 6).Radius(3).Background(badgeColor)
						ui.Text(ctx, badgeText).FontSize(11).FontWeight(600).TextColor(badgeColor).SingleLine()
					})
			})

			ui.Row(ctx).
				FillWidth().
				Padding(7, 10).
				Gap(10).
				Radius(7).
				Background(p.InsetBg).
				Border(1, p.Border).
				AlignItems(ui.Center).
				Children(func() {
					ui.Column(ctx).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(ctx, "接入服务端").FontSize(10).TextColor(p.TextMuted)
						ui.Text(ctx, serverLabel).FontSize(11.5).FontWeight(500).TextColor(p.TextSecondary).SingleLine().Ellipsis("...")
					})
					ui.Column(ctx).AlignItems(ui.End).Gap(1).Shrink(0).Children(func() {
						ui.Text(ctx, "隧道延迟").FontSize(10).TextColor(p.TextMuted)
						ui.Text(ctx, rttText).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine()
					})
					ui.Column(ctx).AlignItems(ui.End).Gap(1).Shrink(0).Children(func() {
						ui.Text(ctx, "客户端版本").FontSize(10).TextColor(p.TextMuted)
						ver := st.Version
						if ver == "" {
							ver = "dev"
						}
						ui.Text(ctx, ver).FontSize(11.5).FontWeight(500).TextColor(p.TextSecondary).SingleLine()
					})
				})

			if st.LastError != "" && !st.Online {
				ui.Text(ctx, "最近错误："+st.LastError).
					FontSize(11).
					TextColor(p.Amber).
					SingleLine().
					Ellipsis("...")
			}
		})
}

func (c *Controller) renderHardwareCard(ctx *ui.Context, snap viewSnapshot, p Palette) {
	m := snap.status.Metrics
	localIP := m.LocalIP
	if localIP == "" {
		localIP = "--"
	}
	pubIP := snap.status.PublicIP
	if pubIP == "" {
		pubIP = "内网直连"
	}

	ui.Column(ctx).
		FillWidth().
		Padding(12, 14).
		Gap(9).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(ctx, "硬件资源与网络摘要").FontSize(12.5).FontWeight(600).TextColor(p.TextPrimary)
				ui.Spacer(ctx)
				ui.Text(ctx, fmt.Sprintf("内网 %s  |  出口 %s", localIP, pubIP)).
					FontSize(10.5).
					TextColor(p.TextMuted).
					SingleLine()
			})

			c.renderMeterBar(ctx, p, "处理器 CPU", m.CPUPercent, FormatPercent(m.CPUPercent))
			memDetail := fmt.Sprintf("%s / %s (%s)", FormatGB(m.MemoryUsedGB), FormatGB(m.MemoryTotalGB), FormatPercent(m.MemoryPercent))
			c.renderMeterBar(ctx, p, "物理内存", m.MemoryPercent, memDetail)
			diskDetail := fmt.Sprintf("可用 %s / %s (%s)", FormatGB(m.DiskCFreeGB), FormatGB(m.DiskCTotalGB), FormatPercent(m.DiskCPercent))
			c.renderMeterBar(ctx, p, "系统盘 C:", m.DiskCPercent, diskDetail)
		})
}

func (c *Controller) renderMeterBar(ctx *ui.Context, p Palette, label string, pct float64, detail string) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	fillCol := p.Emerald
	if pct >= 85 {
		fillCol = p.Rose
	} else if pct >= 70 {
		fillCol = p.Amber
	}
	ratio := float32(pct / 100.0)

	ui.Column(ctx).FillWidth().Gap(4).Children(func() {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(ctx, label).FontSize(11.5).TextColor(p.TextSecondary)
			ui.Spacer(ctx)
			ui.Text(ctx, detail).FontSize(11).FontWeight(500).TextColor(p.TextMuted).SingleLine()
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
		Padding(10, 14).
		Gap(10).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		AlignItems(ui.Center).
		Children(func() {
			ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(ctx, "办公微信只读归档").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Text(ctx, installDesc).FontSize(11).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
			})
			ui.Text(ctx, syncDesc).FontSize(11).FontWeight(500).TextColor(p.TextSecondary).SingleLine()
		})
}

func (c *Controller) renderHomeActionBar(ctx *ui.Context, snap viewSnapshot, p Palette) {
	syncBusy := snap.busyAction == "sync"
	updBusy := snap.busyAction == "update"

	ui.Row(ctx).FillWidth().Gap(8).Children(func() {
		syncBtn := ui.ButtonBase(ctx).
			Grow(1).
			Height(36).
			Radius(8).
			Gap(6).
			Background(p.CardBg).
			Border(1, p.BorderStrong).
			Cursor(ui.CursorPointer).
			Disabled(syncBusy).
			Label("立即同步")
		if syncBtn.Hovered() && !syncBusy {
			syncBtn.Background(p.CardBgHover)
		}
		syncLabel := "立即同步"
		if syncBusy {
			syncLabel = "同步中..."
		}
		syncBtn.Children(func() {
			ui.Icon(ctx, iconRefresh).Size(13, 13).TextColor(p.TextSecondary)
			ui.Text(ctx, syncLabel).FontSize(12).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
		})
		if syncBtn.Clicked() {
			c.triggerSyncNow()
		}

		updBtn := ui.ButtonBase(ctx).
			Grow(1).
			Height(36).
			Radius(8).
			Gap(6).
			Background(p.CardBg).
			Border(1, p.BorderStrong).
			Cursor(ui.CursorPointer).
			Disabled(updBusy).
			Label("检查更新")
		if updBtn.Hovered() && !updBusy {
			updBtn.Background(p.CardBgHover)
		}
		updLabel := "检查更新"
		if updBusy {
			updLabel = "检查中..."
		}
		updBtn.Children(func() {
			ui.Icon(ctx, iconDownload).Size(13, 13).TextColor(p.TextSecondary)
			ui.Text(ctx, updLabel).FontSize(12).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
		})
		if updBtn.Clicked() {
			c.triggerCheckUpdate()
		}

		toolBtn := ui.ButtonBase(ctx).
			Grow(1).
			Height(36).
			Radius(8).
			Gap(6).
			Background(p.AccentBg).
			Border(1, p.AccentBorder).
			Cursor(ui.CursorPointer).
			Label("IT 运维工具箱")
		if toolBtn.Hovered() {
			toolBtn.Border(1, p.Accent)
		}
		toolBtn.Children(func() {
			ui.Icon(ctx, iconWrench).Size(13, 13).TextColor(p.Accent)
			ui.Text(ctx, "IT 运维工具箱").FontSize(12).FontWeight(600).TextColor(p.Accent).SingleLine()
		})
		if toolBtn.Clicked() {
			c.OpenToolbox()
		}
	})
}

func (c *Controller) renderToastOverlay(ctx *ui.Context, snap viewSnapshot, p Palette) {
	bg := p.CardBg
	border := p.BorderStrong
	txtCol := p.TextPrimary
	switch snap.toastTone {
	case ToastSuccess:
		bg = p.EmeraldBg
		border = p.EmeraldBorder
		txtCol = p.Emerald
	case ToastWarning:
		bg = p.AmberBg
		border = p.AmberBorder
		txtCol = p.Amber
	case ToastError:
		bg = p.RoseBg
		border = p.RoseBorder
		txtCol = p.Rose
	}

	ui.Overlay(ctx, func() {
		ui.Row(ctx).
			Absolute().
			Left(16).
			Right(16).
			Bottom(58).
			Justify(ui.Center).
			IgnoreInput(true).
			Children(func() {
				ui.Box(ctx).
					Padding(7, 12).
					Radius(8).
					Background(bg).
					Border(1, border).
					Children(func() {
						ui.Text(ctx, snap.toastText).FontSize(11.5).FontWeight(500).TextColor(txtCol).SingleLine().Ellipsis("...")
					})
			})
	})
}
