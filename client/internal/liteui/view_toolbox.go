package liteui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/pcmanager/pcmanager-agent/internal/ops"
)

func navMeta(nav NavSection) (title, subtitle string) {
	switch nav {
	case NavBackup:
		return "备份与还原", "完整自包含复制备份（Retention=1，不依赖硬链接）与非破坏还原"
	case NavMigration:
		return "目录迁移", "先复制校验再更新 User Shell Folders / 应用目录配置"
	case NavActivation:
		return "系统激活", "查询 Windows 系统授权状态并执行企业 KMS 激活（GBK/ANSI 零乱码）"
	case NavNetDiag:
		return "网络诊断", "网关/百兆降速识别、四层全链路体检、TCP 端口检测、连续 Ping 与双模流式网速测试"
	case NavServer:
		return "服务器配置", "管理接入地址、注册口令、本地运维口令与最近运行日志"
	default:
		return "IT 运维工具", ""
	}
}

func (c *Controller) renderToolContent(ctx *ui.Context, snap viewSnapshot, p Palette) {
	title, subtitle := navMeta(snap.activeNav)

	// 右侧工具区顶部标题栏
	ui.Row(ctx).
		FillWidth().
		Padding(12, 16, 8, 16).
		Gap(10).
		AlignItems(ui.Center).
		BorderColor(p.Border).
		BorderWidth(0, 0, 1, 0).
		Children(func() {
			ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(ctx, title).FontSize(14).FontWeight(600).TextColor(p.TextPrimary).SingleLine()
				if subtitle != "" {
					ui.Text(ctx, subtitle).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
				}
			})

			if !snap.status.ServiceInstalled {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.AmberBg).Border(1, p.AmberBorder).Shrink(0).Children(func() {
					ui.Text(ctx, "未安装服务 · 直接可用").FontSize(10.5).FontWeight(500).TextColor(p.Amber).SingleLine()
				})
			} else if snap.toolboxUnlocked {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.EmeraldBg).Border(1, p.EmeraldBorder).Shrink(0).Children(func() {
					ui.Text(ctx, "已通过口令验证").FontSize(10.5).FontWeight(500).TextColor(p.Emerald).SingleLine()
				})
			} else {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.InsetBg).Border(1, p.Border).Shrink(0).Children(func() {
					ui.Text(ctx, "口令保护已锁定").FontSize(10.5).FontWeight(500).TextColor(p.TextMuted).SingleLine()
				})
			}
		})

	if snap.status.ServiceInstalled && !snap.toolboxUnlocked {
		c.renderUnlockGate(ctx, snap, p)
		return
	}

	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(12, 16, 14, 16).
		Children(func() {
			switch snap.activeNav {
			case NavBackup:
				c.renderBackupSection(ctx, snap, p)
			case NavMigration:
				c.renderMigrationSection(ctx, snap, p)
			case NavActivation:
				c.renderActivationSection(ctx, snap, p)
			case NavNetDiag:
				c.renderNetDiagSection(ctx, snap, p)
			case NavServer:
				c.renderServerSection(ctx, snap, p)
			}
		})
}

func (c *Controller) renderUnlockGate(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Column(ctx).
		Grow(1).
		FillWidth().
		Center().
		Padding(20).
		Children(func() {
			ui.Column(ctx).
				Width(380).
				Padding(20).
				Gap(12).
				Radius(12).
				Background(p.CardBg).
				Border(1, p.Border).
				Children(func() {
					ui.Row(ctx).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(ctx, iconLock).Size(16, 16).TextColor(p.Accent)
						ui.Text(ctx, "请输入本地 IT 管理口令").FontSize(14).FontWeight(600).TextColor(p.TextPrimary)
					})
					hint := "服务守护态下执行本地备份、迁移、激活与服务端改绑需先验密"
					if snap.status.DefaultPassword {
						hint = "当前使用初始默认口令（首次解锁后建议在服务器配置页修改）"
					}
					ui.Text(ctx, hint).FontSize(11).TextColor(p.TextMuted)

					ui.Row(ctx).
						FillWidth().
						Height(34).
						PaddingX(10).
						Radius(8).
						Background(p.InsetBg).
						Border(1, p.BorderStrong).
						AlignItems(ui.Center).
						Children(func() {
							ui.TextInputBase(ctx, &c.passwordInput).
								Password().
								Placeholder("输入管理口令...").
								Grow(1).
								MinWidth(0).
								FontSize(12.5).
								Label("运维口令输入框")
						})

					unlockBtn := ui.ButtonBase(ctx).
						FillWidth().
						Height(34).
						Radius(8).
						Background(p.AccentBg).
						Border(1, p.AccentBorder).
						Cursor(ui.CursorPointer).
						Label("解锁工具箱")
					if unlockBtn.Hovered() {
						unlockBtn.Border(1, p.Accent)
					}
					unlockBtn.Children(func() {
						ui.Text(ctx, "验证并解锁").FontSize(12.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if unlockBtn.Clicked() {
						c.triggerUnlockToolbox()
					}
				})
		})
}

func (c *Controller) renderBackupSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：勾选备份来源目录 + 空间预估 + 执行按钮
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(9).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "待备份数据目录").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)

				ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(6).Children(func() {
					for _, t := range snap.backupTargets {
						tgt := t
						checked := snap.selectedBackups[tgt.Key]
						rowBtn := ui.ButtonBase(ctx).
							FillWidth().
							Height(34).
							PaddingX(9).
							Gap(8).
							Radius(7).
							Background(p.InsetBg).
							Border(1, p.Border).
							Justify(ui.Start).
							AlignItems(ui.Center).
							Disabled(!tgt.Exists).
							Cursor(ui.CursorPointer).
							Label("勾选备份-" + tgt.Key)
						rowBtn.Children(func() {
							boxBg := p.CardBg
							boxBorder := p.BorderStrong
							if checked && tgt.Exists {
								boxBg = p.AccentBg
								boxBorder = p.AccentBorder
							}
							ui.Box(ctx).Size(14, 14).Radius(4).Background(boxBg).Border(1, boxBorder).Center().Shrink(0).Children(func() {
								if checked && tgt.Exists {
									ui.Icon(ctx, iconCheck).Size(9, 9).TextColor(p.Accent)
								}
							})
							ui.Text(ctx, tgt.DisplayName).FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine().Shrink(0)
							ui.Text(ctx, tgt.SourcePath).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
						})
						if rowBtn.Clicked() {
							c.toggleBackupTarget(tgt.Key)
						}
					}
				})

				if snap.backupAnalysis != nil {
					a := snap.backupAnalysis
					ui.Box(ctx).FillWidth().Padding(8, 10).Radius(7).Background(p.InsetBg).Border(1, p.Border).Children(func() {
						ui.Text(ctx, fmt.Sprintf("预估：完整复制需 %s | 唯一物理 %s | 硬链接 %d 个",
							ops.FormatBytes(a.TotalLogicalBytes), ops.FormatBytes(a.UniqueBytes), a.HardlinkedFiles)).
							FontSize(10.5).TextColor(p.TextSecondary)
					})
				}

				ui.Row(ctx).FillWidth().Gap(8).Children(func() {
					anBtn := ui.ButtonBase(ctx).
						Grow(1).Height(32).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("空间预估")
					anBtn.Children(func() {
						ui.Text(ctx, "空间预估").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
					})
					if anBtn.Clicked() {
						c.triggerAnalyzeBackup()
					}

					goBtn := ui.ButtonBase(ctx).
						Grow(1).Height(32).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("开始备份")
					goBtn.Children(func() {
						txt := "开始备份"
						if snap.busyAction == "backup" {
							txt = "备份中..."
						}
						ui.Text(ctx, txt).FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if goBtn.Clicked() {
						c.triggerRunBackup()
					}
				})
			})

		// 右栏：目标盘选择 + 历史副本非破坏还原
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Gap(10).
			Children(func() {
				ui.Column(ctx).
					FillWidth().
					Padding(12, 14).
					Gap(8).
					Radius(10).
					Background(p.CardBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "目标盘路径（支持 exFAT U 盘 / 移动硬盘）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						ui.Row(ctx).
							FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
							Children(func() {
								ui.TextInputBase(ctx, &c.backupDestInput).
									Placeholder(`例如 D:\ 或 E:\`).
									Grow(1).MinWidth(0).FontSize(12).Label("备份目标路径")
							})

						if len(snap.drives) > 0 {
							ui.Row(ctx).FillWidth().Gap(5).Wrap().Children(func() {
								for _, drv := range snap.drives {
									d := drv
									chip := ui.ButtonBase(ctx).
										Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
										Label("选择盘符-" + d.Root)
									if chip.Hovered() {
										chip.Background(p.InsetBgHover)
									}
									chip.Children(func() {
										ui.Text(ctx, fmt.Sprintf("%s (%s 可用 %s)", d.Root, d.DriveType, ops.FormatBytes(d.FreeBytes))).
											FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
									})
									if chip.Clicked() {
										c.backupDestInput = d.Root
										c.loadNavDataAsync(NavBackup)
									}
								}
							})
						}
					})

				ui.Column(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(12, 14).
					Gap(8).
					Radius(10).
					Background(p.CardBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "目标盘历史备份（非破坏还原默认跳过已存在文件）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						if len(snap.existingBackups) == 0 {
							ui.Text(ctx, "当前路径未检测到历史备份副本").FontSize(11).TextColor(p.TextMuted)
							return
						}
						ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(6).Children(func() {
							for _, bk := range snap.existingBackups {
								item := bk
								ui.Row(ctx).FillWidth().Padding(8, 10).Gap(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
									ui.Column(ctx).Grow(1).MinWidth(0).Gap(1).Children(func() {
										ui.Text(ctx, item.Name).FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
										ui.Text(ctx, fmt.Sprintf("%s · %s", item.Manifest.CreatedAt, ops.FormatBytes(item.Manifest.LogicalBytes))).
											FontSize(10.5).TextColor(p.TextMuted).SingleLine()
									})
									rstBtn := ui.ButtonBase(ctx).
										Height(26).PaddingX(9).Radius(6).Background(p.EmeraldBg).Border(1, p.EmeraldBorder).Cursor(ui.CursorPointer).
										Disabled(snap.busyAction != "").Label("非破坏还原-" + item.Name)
									rstBtn.Children(func() {
										ui.Text(ctx, "非破坏还原").FontSize(11).FontWeight(600).TextColor(p.Emerald).SingleLine()
									})
									if rstBtn.Clicked() {
										c.triggerRestoreBackup(item.FullPath)
									}
								})
							}
						})
					})
			})
	})
}

func (c *Controller) renderMigrationSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：可迁移目录列表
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
				ui.Text(ctx, "可迁移用户与办公目录").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(7).Children(func() {
					for _, mt := range snap.migrationTargets {
						tgt := mt
						ui.Row(ctx).
							FillWidth().Padding(9, 10).Gap(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
							Children(func() {
								ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(ctx, tgt.DisplayName).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary)
									ui.Text(ctx, tgt.CurrentPath).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
								})
								btn := ui.ButtonBase(ctx).
									Height(28).PaddingX(10).Radius(6).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
									Disabled(!tgt.Exists || snap.busyAction != "").Label("迁移-" + tgt.Key)
								btn.Children(func() {
									ui.Text(ctx, "安全迁移").FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
								})
								if btn.Clicked() {
									c.triggerMigrateTarget(tgt)
								}
							})
					}
				})
			})

		// 右栏：目标路径 + 快捷盘符 + 迁移安全说明
		ui.Column(ctx).
			Grow(9).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "迁移目标根路径").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Row(ctx).
					FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
					Children(func() {
						ui.TextInputBase(ctx, &c.migrateDestInput).
							Placeholder(`例如 D:\UserData`).
							Grow(1).MinWidth(0).FontSize(12).Label("迁移目标路径")
					})

				if len(snap.drives) > 0 {
					ui.Row(ctx).FillWidth().Gap(5).Wrap().Children(func() {
						for _, drv := range snap.drives {
							d := drv
							chip := ui.ButtonBase(ctx).
								Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
								Label("迁移盘符-" + d.Root)
							if chip.Hovered() {
								chip.Background(p.InsetBgHover)
							}
							chip.Children(func() {
								ui.Text(ctx, fmt.Sprintf("%s (可用 %s)", d.Root, ops.FormatBytes(d.FreeBytes))).
									FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
							})
							if chip.Clicked() {
								c.migrateDestInput = d.Root
							}
						}
					})
				}

				ui.Column(ctx).FillWidth().Padding(10).Gap(5).Radius(8).Background(p.InsetBg).Border(1, p.Border).Children(func() {
					ui.Text(ctx, "安全迁移保护规则").FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary)
					ui.Text(ctx, "1. 先执行完整复制并逐文件大小校验，避免中断导致丢数。").FontSize(10.5).TextColor(p.TextMuted)
					ui.Text(ctx, "2. 校验无误后更新注册表 User Shell Folders / 应用配置指向。").FontSize(10.5).TextColor(p.TextMuted)
					ui.Text(ctx, "3. 默认保留源目录副本，确认业务正常后可手动释放旧空间。").FontSize(10.5).TextColor(p.TextMuted)
				})
			})
	})
}

func (c *Controller) renderActivationSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：系统授权详情
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(ctx, iconShield).Size(14, 14).TextColor(p.Accent)
						ui.Text(ctx, "Windows 系统授权状态").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
					})
					ui.Spacer(ctx)
					refBtn := ui.ButtonBase(ctx).
						Height(26).PaddingX(9).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("刷新激活状态")
					refBtn.Children(func() {
						ui.Text(ctx, "刷新状态").FontSize(11).TextColor(p.TextSecondary).SingleLine()
					})
					if refBtn.Clicked() {
						c.triggerRefreshActivation()
					}
				})

				if st := snap.activationStatus; st != nil {
					statusCol := p.Amber
					statusBg := p.AmberBg
					statusBorder := p.AmberBorder
					if st.Activated {
						statusCol = p.Emerald
						statusBg = p.EmeraldBg
						statusBorder = p.EmeraldBorder
					}
					ui.Column(ctx).FillWidth().Padding(12).Gap(8).Radius(8).Background(p.InsetBg).Border(1, p.Border).Children(func() {
						ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(ctx, nonEmpty(st.OSCaption, "Windows 操作系统")).FontSize(12.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
							ui.Box(ctx).Padding(2, 8).Radius(5).Background(statusBg).Border(1, statusBorder).Shrink(0).Children(func() {
								ui.Text(ctx, st.LicenseStatusText).FontSize(11).FontWeight(600).TextColor(statusCol).SingleLine()
							})
						})
						ui.Text(ctx, "授权通道："+nonEmpty(st.Channel, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, "产品密钥尾号："+nonEmpty(st.PartialProductKey, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, "当前 KMS 主机："+nonEmpty(st.KMSServer, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, fmt.Sprintf("宽限剩余天数：%d 天", st.GraceDays)).FontSize(11).TextColor(p.TextSecondary)
					})
				} else {
					ui.Text(ctx, "点击「刷新状态」查询当前系统授权详情").FontSize(11).TextColor(p.TextMuted)
				}
			})

		// 右栏：企业 KMS 激活与输出
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "企业 KMS 服务器激活").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Row(ctx).FillWidth().Gap(8).Children(func() {
					ui.Row(ctx).Grow(1).MinWidth(0).Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
						ui.TextInputBase(ctx, &c.kmsServerInput).Placeholder("kms.03k.org").Grow(1).MinWidth(0).FontSize(12).Label("KMS服务器输入框")
					})
					kmsBtn := ui.ButtonBase(ctx).
						Height(32).PaddingX(12).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("执行KMS激活")
					kmsBtn.Children(func() {
						lbl := "企业 KMS 激活"
						if snap.busyAction == "act-kms" {
							lbl = "激活中..."
						}
						ui.Text(ctx, lbl).FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if kmsBtn.Clicked() {
						c.triggerActivateKMS()
					}
				})

				ui.Column(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(10).
					Gap(4).
					Radius(8).
					Background(p.InsetBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "激活命令输出日志").FontSize(11).FontWeight(600).TextColor(p.TextSecondary)
						if snap.activationLog == "" {
							ui.Text(ctx, "尚未执行激活命令；输出将按系统 ANSI/GBK 代码页自动解码").FontSize(10.5).TextColor(p.TextMuted)
						} else {
							ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Children(func() {
								ui.Text(ctx, snap.activationLog).FontSize(10.5).TextColor(p.TextSecondary)
							})
						}
					})
			})
	})
}

func (c *Controller) renderNetDiagSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	activeTab := snap.netTab
	if activeTab == "" {
		activeTab = NetTabLinkCheck
	}

	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Gap(8).
		Children(func() {
			// 顶部三段式视图切换 + 右侧「刷新网卡」与「一键刷新 DNS」常驻工具条
			ui.Row(ctx).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				tabs := []struct {
					tab   NetDiagTab
					text  string
					label string
				}{
					{NetTabLinkCheck, "全链路体检", "网络视图-全链路体检"},
					{NetTabPing, "连续 Ping (含网关)", "网络视图-连续Ping"},
					{NetTabSpeedTest, "网速测试", "网络视图-网速测试"},
				}
				ui.Row(ctx).Padding(2).Gap(3).Radius(8).Background(p.CardBg).Border(1, p.Border).Children(func() {
					for _, item := range tabs {
						it := item
						active := activeTab == it.tab
						bg := ui.Transparent
						border := ui.Transparent
						txtCol := p.TextSecondary
						weight := 500
						if active {
							bg = p.AccentBg
							border = p.AccentBorder
							txtCol = p.Accent
							weight = 600
						}
						btn := ui.ButtonBase(ctx).
							Height(26).PaddingX(10).Radius(6).Background(bg).Border(1, border).Cursor(ui.CursorPointer).Label(it.label)
						if btn.Hovered() && !active {
							btn.Background(p.InsetBg)
						}
						btn.Children(func() {
							ui.Text(ctx, it.text).FontSize(11).FontWeight(weight).TextColor(txtCol).SingleLine()
						})
						if btn.Clicked() && !active {
							c.SelectNetTab(it.tab)
						}
					}
				})

				ui.Spacer(ctx)

				refBtn := ui.ButtonBase(ctx).
					Height(28).PaddingX(9).Radius(7).Gap(4).Background(p.CardBg).Border(1, p.Border).Cursor(ui.CursorPointer).Label("刷新网卡信息")
				if refBtn.Hovered() {
					refBtn.Background(p.CardBgHover)
				}
				refBtn.Children(func() {
					ui.Icon(ctx, iconRefresh).Size(11, 11).TextColor(p.TextSecondary)
					ui.Text(ctx, "刷新网卡").FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
				})
				if refBtn.Clicked() {
					c.triggerRefreshTopology()
				}

				dnsBusy := snap.busyAction == "flush-dns"
				dnsBtn := ui.ButtonBase(ctx).
					Height(28).PaddingX(10).Radius(7).Background(p.CardBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
					Disabled(dnsBusy).Label("一键刷新DNS")
				if dnsBtn.Hovered() && !dnsBusy {
					dnsBtn.Background(p.CardBgHover)
				}
				dnsLbl := "一键刷新 DNS"
				if dnsBusy {
					dnsLbl = "刷新中..."
				}
				dnsBtn.Children(func() {
					ui.Text(ctx, dnsLbl).FontSize(10.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
				})
				if dnsBtn.Clicked() {
					c.triggerFlushDNS()
				}
			})

			switch activeTab {
			case NetTabPing:
				c.renderNetPingSubView(ctx, snap, p)
			case NetTabSpeedTest:
				c.renderNetSpeedSubView(ctx, snap, p)
			default:
				c.renderNetLinkCheckSubView(ctx, snap, p)
			}
		})
}

func (c *Controller) renderNetLinkCheckSubView(ctx *ui.Context, snap viewSnapshot, p Palette) {
	topo := ops.NetworkTopology{}
	if snap.netTopology != nil {
		topo = *snap.netTopology
	}

	// 1. 本机网卡与默认网关拓扑信息卡
	ui.Column(ctx).
		FillWidth().Padding(10, 12).Gap(6).Radius(10).Background(p.CardBg).Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				adapterTitle := nonEmpty(topo.AdapterName, nonEmpty(topo.Description, "未检测到活动网卡"))
				ui.Text(ctx, adapterTitle).FontSize(12).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")

				ui.Box(ctx).Padding(1, 6).Radius(4).Background(p.InsetBg).Border(1, p.Border).Shrink(0).Children(func() {
					ui.Text(ctx, ops.InterfaceTypeLabel(topo.InterfaceType)).FontSize(10).TextColor(p.TextSecondary).SingleLine()
				})

				if topo.LinkSpeedMbps > 0 {
					spBg := p.EmeraldBg
					spBorder := p.EmeraldBorder
					spCol := p.Emerald
					spTxt := fmt.Sprintf("%d Mbps", topo.LinkSpeedMbps)
					if topo.LinkDegraded {
						spBg = p.AmberBg
						spBorder = p.AmberBorder
						spCol = p.Amber
						spTxt = fmt.Sprintf("%d Mbps 百兆降速", topo.LinkSpeedMbps)
					}
					ui.Box(ctx).Padding(1, 6).Radius(4).Background(spBg).Border(1, spBorder).Shrink(0).Children(func() {
						ui.Text(ctx, spTxt).FontSize(10).FontWeight(600).TextColor(spCol).SingleLine()
					})
				}

				ui.Spacer(ctx)

				checkBusy := snap.busyAction == "link-check"
				checkBtn := ui.ButtonBase(ctx).
					Height(28).PaddingX(12).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
					Disabled(checkBusy).Label("开始四层体检")
				if checkBtn.Hovered() && !checkBusy {
					checkBtn.Border(1, p.Accent)
				}
				chkText := "一键开始四层体检"
				if checkBusy {
					chkText = "体检探测中..."
				}
				checkBtn.Children(func() {
					ui.Text(ctx, chkText).FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
				})
				if checkBtn.Clicked() {
					c.triggerRunLinkCheck()
				}
			})

			ipDisp := nonEmpty(topo.LocalIP, "--")
			if topo.CIDRPrefix > 0 && topo.LocalIP != "" {
				ipDisp = fmt.Sprintf("%s/%d", topo.LocalIP, topo.CIDRPrefix)
			}
			dnsDisp := "--"
			if len(topo.DNSServers) > 0 {
				dnsDisp = strings.Join(topo.DNSServers, ", ")
			}
			metaLine := fmt.Sprintf("本机 IP: %s  ·  默认网关: %s  ·  DNS: %s  ·  MAC: %s",
				ipDisp, nonEmpty(topo.GatewayIP, "--"), dnsDisp, nonEmpty(topo.MACAddress, "--"))
			ui.Text(ctx, metaLine).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...").Tooltip(metaLine)

			if topo.LinkDegraded && topo.LinkWarning != "" {
				ui.Text(ctx, "链路告警："+topo.LinkWarning).FontSize(10.5).FontWeight(500).TextColor(p.Amber).SingleLine().Ellipsis("...")
			}
		})

	// 2. 四层全链路逐跳体检状态卡 + 定界结论
	ui.Column(ctx).
		Grow(1).MinHeight(0).FillWidth().Padding(10, 12).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
		Children(func() {
			if lc := snap.linkCheck; lc != nil {
				vBg, vBorder, vCol := p.EmeraldBg, p.EmeraldBorder, p.Emerald
				if lc.Verdict == "warn" {
					vBg, vBorder, vCol = p.AmberBg, p.AmberBorder, p.Amber
				} else if lc.Verdict == "fail" {
					vBg, vBorder, vCol = p.RoseBg, p.RoseBorder, p.Rose
				}
				ui.Column(ctx).FillWidth().Padding(7, 10).Gap(2).Radius(7).Background(vBg).Border(1, vBorder).Children(func() {
					ui.Text(ctx, lc.Summary).FontSize(11.5).FontWeight(600).TextColor(vCol).SingleLine().Ellipsis("...")
					ui.Text(ctx, lc.Advice).FontSize(10.5).TextColor(p.TextSecondary).SingleLine().Ellipsis("...").Tooltip(lc.Advice)
				})

				ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(8).Children(func() {
					for _, h := range lc.Hops {
						c.renderLinkHopCard(ctx, p, h)
					}
				})
			} else {
				ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(8).Children(func() {
					placeholders := []ops.HopCheckResult{
						{Layer: ops.LayerGateway, Title: "L1 默认网关", Target: nonEmpty(topo.GatewayIP, "待检测"), Status: "skip", Detail: "探测本机到默认网关的局域网延迟与丢包"},
						{Layer: ops.LayerDNS, Title: "L2 DNS 解析", Target: firstOrFallback(topo.DNSServers, "系统 DNS"), Status: "skip", Detail: "验证首选 DNS 响应与公共域名解析耗时"},
						{Layer: ops.LayerServer, Title: "L3 管理服务端", Target: nonEmpty(ops.ExtractHostFromURL(snap.status.ServerURL), "未配置"), Status: "skip", Detail: "校验本机到管理服务端的 HTTP 握手连通性"},
						{Layer: ops.LayerInternet, Title: "L4 公共互联网", Target: "223.5.5.5 / HTTP", Status: "skip", Detail: "检测公网 IP 与 HTTP 204 外网访问能力"},
					}
					for _, ph := range placeholders {
						c.renderLinkHopCard(ctx, p, ph)
					}
				})
			}
		})

	// 3. 底部 TCP 端口连通检测条
	ui.Column(ctx).
		FillWidth().Padding(9, 12).Gap(6).Radius(10).Background(p.CardBg).Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(ctx, "TCP 端口探测").FontSize(11).FontWeight(600).TextColor(p.TextPrimary).Shrink(0)
				ui.Row(ctx).Grow(1).MinWidth(130).Height(28).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
					ui.TextInputBase(ctx, &c.tcpTargetInput).Placeholder("主机:端口，如 192.168.1.1:80").Grow(1).MinWidth(0).FontSize(11.5).Label("TCP端口输入框")
				})

				gwHost := nonEmpty(topo.GatewayIP, "192.168.1.1")
				presets := []struct {
					label  string
					target string
				}{
					{"网关:80", gwHost + ":80"},
					{"445 共享", gwHost + ":445"},
					{"3389 远桌", "127.0.0.1:3389"},
					{"9100 打印", gwHost + ":9100"},
					{"443", "www.baidu.com:443"},
				}
				for _, pr := range presets {
					item := pr
					pBtn := ui.ButtonBase(ctx).
						Height(26).PaddingX(7).Radius(5).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
						Label("TCP预设-" + item.label)
					if pBtn.Hovered() {
						pBtn.Background(p.InsetBgHover)
					}
					pBtn.Children(func() {
						ui.Text(ctx, item.label).FontSize(10).TextColor(p.TextSecondary).SingleLine()
					})
					if pBtn.Clicked() {
						c.tcpTargetInput = item.target
						c.Invalidate()
					}
				}

				probeBusy := snap.busyAction == "tcp-probe"
				probeBtn := ui.ButtonBase(ctx).
					Height(28).PaddingX(10).Radius(6).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
					Disabled(probeBusy).Label("探测TCP端口")
				probeBtn.Children(func() {
					txt := "探测端口"
					if probeBusy {
						txt = "探测中..."
					}
					ui.Text(ctx, txt).FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
				})
				if probeBtn.Clicked() {
					c.triggerProbeTCP()
				}
			})

			if tp := snap.tcpProbe; tp != nil {
				col := p.Rose
				msg := fmt.Sprintf("探测结果：%s 不可达（%d/%d）· %s", tp.Target, tp.Succeeded, tp.Attempts, nonEmpty(tp.Error, "连接失败"))
				if tp.Reachable {
					col = p.Emerald
					msg = fmt.Sprintf("探测结果：%s 端口开放可达（%d/%d 成功，平均握手 %.1f ms）", tp.Target, tp.Succeeded, tp.Attempts, tp.AvgLatencyMs)
				}
				ui.Text(ctx, msg).FontSize(10.5).FontWeight(500).TextColor(col).SingleLine().Ellipsis("...")
			}
		})
}

func (c *Controller) renderLinkHopCard(ctx *ui.Context, p Palette, h ops.HopCheckResult) {
	badgeTxt, bg, border, col := "待检", p.InsetBg, p.Border, p.TextMuted
	switch h.Status {
	case "ok":
		badgeTxt, bg, border, col = "正常", p.EmeraldBg, p.EmeraldBorder, p.Emerald
	case "warn":
		badgeTxt, bg, border, col = "告警", p.AmberBg, p.AmberBorder, p.Amber
	case "fail":
		badgeTxt, bg, border, col = "异常", p.RoseBg, p.RoseBorder, p.Rose
	case "skip":
		badgeTxt = "待检"
	}

	ui.Column(ctx).
		Grow(1).MinWidth(0).FillHeight().Padding(9, 10).Gap(5).Radius(8).Background(p.InsetBg).Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(ctx, h.Title).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
				ui.Box(ctx).Padding(1, 5).Radius(4).Background(bg).Border(1, border).Shrink(0).Children(func() {
					ui.Text(ctx, badgeTxt).FontSize(9.5).FontWeight(600).TextColor(col).SingleLine()
				})
			})
			ui.Text(ctx, nonEmpty(h.Target, "--")).FontSize(10).TextColor(p.TextSecondary).SingleLine().Ellipsis("...")
			if h.LatencyMs > 0 || h.LossPercent > 0 {
				ui.Text(ctx, fmt.Sprintf("耗时 %.1f ms · 丢包 %.0f%%", h.LatencyMs, h.LossPercent)).
					FontSize(10).FontWeight(600).TextColor(col).SingleLine()
			}
			ui.Text(ctx, h.Detail).FontSize(10).TextColor(p.TextMuted).Tooltip(h.Detail)
		})
}

func (c *Controller) renderNetPingSubView(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.pingStats
	topo := ops.NetworkTopology{}
	if snap.netTopology != nil {
		topo = *snap.netTopology
	}
	serverHost := ops.ExtractHostFromURL(snap.status.ServerURL)

	ui.Column(ctx).
		Grow(1).MinHeight(0).FillWidth().Padding(11, 13).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
		Children(func() {
			// 目标输入 + 开始/停止按钮
			ui.Row(ctx).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(ctx).Grow(1).MinWidth(0).Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
					ui.TextInputBase(ctx, &c.pingHostInput).Placeholder("输入 IP 或域名，或点击下方默认网关/DNS 快捷目标").Grow(1).MinWidth(0).FontSize(12).Label("测速主机输入框")
				})

				bg, border, txtCol, btnLabel := p.EmeraldBg, p.EmeraldBorder, p.Emerald, "开始测速"
				if snap.pingRunning {
					bg, border, txtCol, btnLabel = p.RoseBg, p.RoseBorder, p.Rose, "停止测速"
				}
				pingBtn := ui.ButtonBase(ctx).
					Height(32).PaddingX(14).Radius(7).Background(bg).Border(1, border).Cursor(ui.CursorPointer).Label("切换ICMP测速")
				pingBtn.Children(func() {
					ui.Text(ctx, btnLabel).FontSize(11.5).FontWeight(600).TextColor(txtCol).SingleLine()
				})
				if pingBtn.Clicked() {
					c.triggerTogglePing()
				}
			})

			// 动态一键快捷目标：默认网关 / 本机 DNS / 管理服务端 / 公共 DNS
			type pingPreset struct {
				text   string
				host   string
				label  string
				accent bool
			}
			var presets []pingPreset
			if topo.GatewayIP != "" {
				presets = append(presets, pingPreset{
					text:   fmt.Sprintf("默认网关 (%s)", topo.GatewayIP),
					host:   topo.GatewayIP,
					label:  "Ping目标-默认网关",
					accent: true,
				})
			}
			if len(topo.DNSServers) > 0 {
				presets = append(presets, pingPreset{
					text:  fmt.Sprintf("本机 DNS (%s)", topo.DNSServers[0]),
					host:  topo.DNSServers[0],
					label: "Ping目标-本机DNS",
				})
			}
			if serverHost != "" {
				presets = append(presets, pingPreset{
					text:  "管理服务端 (" + serverHost + ")",
					host:  serverHost,
					label: "Ping目标-管理服务端",
				})
			}
			presets = append(presets,
				pingPreset{text: "223.5.5.5", host: "223.5.5.5", label: "测速预设-223.5.5.5"},
				pingPreset{text: "114.114.114.114", host: "114.114.114.114", label: "测速预设-114.114.114.114"},
			)

			ui.Row(ctx).FillWidth().Gap(5).Wrap().Children(func() {
				for _, pr := range presets {
					item := pr
					chipBg := p.InsetBg
					chipBorder := p.Border
					chipCol := p.TextSecondary
					if item.accent {
						chipBg = p.AccentBg
						chipBorder = p.AccentBorder
						chipCol = p.Accent
					}
					pBtn := ui.ButtonBase(ctx).
						Height(25).PaddingX(8).Radius(6).Background(chipBg).Border(1, chipBorder).Cursor(ui.CursorPointer).
						Label(item.label)
					if pBtn.Hovered() && !item.accent {
						pBtn.Background(p.InsetBgHover)
					}
					pBtn.Children(func() {
						ui.Text(ctx, item.text).FontSize(10.5).FontWeight(500).TextColor(chipCol).SingleLine()
					})
					if pBtn.Clicked() {
						c.pingHostInput = item.host
						if snap.pingRunning {
							c.startPing()
						} else {
							c.Invalidate()
						}
					}
				}
			})

			// 宽幅原生 GPU 自绘延迟折线图（含底部丢包红色断流柱标记）
			ui.Box(ctx).
				Grow(1).MinHeight(150).FillWidth().Radius(8).Background(p.InsetBg).Border(1, p.Border).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					drawPingSparkline(pt, r, st.Samples, p)
				})

			// 延迟与丢包 6 项统计指标栏
			ui.Row(ctx).FillWidth().Gap(7).Children(func() {
				renderMetricChip(ctx, p, "当前延迟", fmtMs(st.LastMs))
				renderMetricChip(ctx, p, "平均延迟", fmtMs(st.AvgMs))
				renderMetricChip(ctx, p, "最大延迟", fmtMs(st.MaxMs))
				renderMetricChip(ctx, p, "网络抖动", fmtMs(st.JitterMs))
				renderMetricChip(ctx, p, "丢包率", fmt.Sprintf("%.1f%%", st.LossPercent))
				renderMetricChip(ctx, p, "解析地址", nonEmpty(st.ResolvedIP, "--"))
			})
		})
}

func (c *Controller) renderNetSpeedSubView(ctx *ui.Context, snap viewSnapshot, p Palette) {
	mode := snap.speedMode
	if mode != ops.SpeedModeServer {
		mode = ops.SpeedModeInternet
	}

	var dlText, ulText, pingText, jitterText = "--", "--", "--", "--"
	var providerText, noteText, errText string
	if res := snap.speedResult; res != nil {
		if res.DownloadMbps > 0 {
			dlText = fmt.Sprintf("%.1f Mbps", res.DownloadMbps)
		}
		if res.UploadRestricted {
			ulText = "受限"
		} else if res.UploadMbps > 0 {
			ulText = fmt.Sprintf("%.1f Mbps", res.UploadMbps)
		}
		if res.PingMs > 0 {
			pingText = fmtMs(res.PingMs)
		}
		if res.JitterMs > 0 {
			jitterText = fmtMs(res.JitterMs)
		}
		providerText = res.Provider
		noteText = res.Note
		errText = res.Error
	} else if snap.speedRunning && snap.speedLiveMbps > 0 {
		dlText = fmt.Sprintf("%.1f Mbps", snap.speedLiveMbps)
	}

	ui.Column(ctx).
		Grow(1).MinHeight(0).FillWidth().Padding(11, 13).Gap(9).Radius(10).Background(p.CardBg).Border(1, p.Border).
		Children(func() {
			// 模式切换 + 当前阶段 + 开始/停止测速
			ui.Row(ctx).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(ctx).Padding(2).Gap(3).Radius(7).Background(p.InsetBg).Border(1, p.Border).Children(func() {
					modes := []struct {
						id    string
						text  string
						label string
					}{
						{ops.SpeedModeInternet, "外网宽带测速", "测速模式-外网"},
						{ops.SpeedModeServer, "内网服务端测速", "测速模式-内网"},
					}
					for _, m := range modes {
						item := m
						active := mode == item.id
						bg, border, col := ui.Transparent, ui.Transparent, p.TextSecondary
						if active {
							bg, border, col = p.AccentBg, p.AccentBorder, p.Accent
						}
						btn := ui.ButtonBase(ctx).
							Height(26).PaddingX(10).Radius(5).Background(bg).Border(1, border).Cursor(ui.CursorPointer).Label(item.label)
						btn.Children(func() {
							ui.Text(ctx, item.text).FontSize(11).FontWeight(600).TextColor(col).SingleLine()
						})
						if btn.Clicked() && !active {
							c.SelectSpeedMode(item.id)
						}
					}
				})

				stage := snap.speedStage
				if stage == "" {
					if mode == ops.SpeedModeServer {
						stage = "零磁盘流式测速（实测本机到管理服务端内网吞吐）"
					} else {
						stage = "多源自动竞速择优（限时流式采样，随时可中断）"
					}
				}
				if providerText != "" && !strings.Contains(stage, providerText) {
					stage = providerText + " · " + stage
				}
				ui.Text(ctx, stage).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)

				btnBg, btnBorder, btnCol, btnText := p.EmeraldBg, p.EmeraldBorder, p.Emerald, "开始网速测试"
				if snap.speedRunning {
					btnBg, btnBorder, btnCol, btnText = p.RoseBg, p.RoseBorder, p.Rose, "停止测速"
				}
				spBtn := ui.ButtonBase(ctx).
					Height(30).PaddingX(13).Radius(7).Background(btnBg).Border(1, btnBorder).Cursor(ui.CursorPointer).Label("切换带宽测速")
				spBtn.Children(func() {
					ui.Text(ctx, btnText).FontSize(11.5).FontWeight(600).TextColor(btnCol).SingleLine()
				})
				if spBtn.Clicked() {
					c.triggerToggleSpeedTest()
				}
			})

			// 四大核心仪表卡：下载 / 上传 / 基准延迟 / 抖动
			ui.Row(ctx).FillWidth().Gap(8).Children(func() {
				renderSpeedKPICard(ctx, p, "下载速率", dlText, p.Emerald)
				renderSpeedKPICard(ctx, p, "上传速率", ulText, p.Accent)
				renderSpeedKPICard(ctx, p, "基准延迟", pingText, p.TextPrimary)
				renderSpeedKPICard(ctx, p, "网络抖动", jitterText, p.TextPrimary)
			})

			// 宽幅原生 GPU 实时速率采样曲线图
			samples := snap.speedSamples
			if len(samples) == 0 && snap.speedResult != nil {
				samples = snap.speedResult.SamplesMbps
			}
			ui.Box(ctx).
				Grow(1).MinHeight(140).FillWidth().Radius(8).Background(p.InsetBg).Border(1, p.Border).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					drawSpeedSparkline(pt, r, samples, mode, p)
				})

			if errText != "" {
				ui.Text(ctx, "测速异常："+errText).FontSize(10.5).TextColor(p.Rose).SingleLine().Ellipsis("...")
			} else if noteText != "" {
				ui.Text(ctx, "提示："+noteText).FontSize(10.5).TextColor(p.Amber).SingleLine().Ellipsis("...")
			}
		})
}

func renderSpeedKPICard(ctx *ui.Context, p Palette, title, value string, valCol ui.Color) {
	ui.Column(ctx).
		Grow(1).MinWidth(0).Padding(9, 10).Gap(3).Radius(8).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
		Children(func() {
			ui.Text(ctx, title).FontSize(10).TextColor(p.TextMuted).SingleLine()
			ui.Text(ctx, value).FontSize(14).FontWeight(700).TextColor(valCol).SingleLine().Ellipsis("...")
		})
}

func drawPingSparkline(pt *ui.Painter, r ui.Rect, samples []ops.PingSample, p Palette) {
	padX, padY := float32(12), float32(16)
	chartW := r.W - padX*2
	chartH := r.H - padY*2
	if chartW <= 4 || chartH <= 4 {
		return
	}
	for i := 0; i < 4; i++ {
		y := r.Y + padY + chartH*float32(i)/3.0
		pt.Line(r.X+padX, y, r.X+r.W-padX, y, 1, p.ChartGrid)
	}
	if len(samples) == 0 {
		pt.Text(r.X+padX, r.Y+r.H/2-6, "点击上方快捷目标（如默认网关）并「开始测速」绘制实时 ICMP 延迟曲线", 11, p.TextMuted)
		return
	}

	maxRTT := 20.0
	for _, s := range samples {
		if s.Success && s.RTTMs > maxRTT {
			maxRTT = s.RTTMs
		}
	}
	maxRTT = math.Ceil(maxRTT/10.0) * 10.0

	denom := float32(len(samples) - 1)
	if denom < 1 {
		denom = 1
	}
	flushRun := func(run [][2]float32) {
		if len(run) >= 2 {
			pt.StrokePolyline(run, 2, p.ChartLine)
		}
		if len(run) == 1 {
			pt.Fill(ui.Rect{X: run[0][0] - 2.5, Y: run[0][1] - 2.5, W: 5, H: 5}, p.ChartLine, 2.5)
		}
	}
	var run [][2]float32
	for i, s := range samples {
		x := r.X + padX + chartW*(float32(i)/denom)
		if !s.Success {
			flushRun(run)
			run = run[:0]
			// 丢包断流红色标记柱（竖向淡红提示带 + 底部红柱）
			pt.Fill(ui.Rect{X: x - 2, Y: r.Y + padY, W: 4, H: chartH}, p.RoseBg, 2)
			pt.Fill(ui.Rect{X: x - 2.5, Y: r.Y + r.H - padY - 12, W: 5, H: 12}, p.Rose, 2)
			continue
		}
		norm := float32(s.RTTMs / maxRTT)
		if norm > 1 {
			norm = 1
		}
		y := r.Y + padY + chartH*(1.0-norm)
		run = append(run, [2]float32{x, y})
	}
	flushRun(run)
	pt.Text(r.X+padX, r.Y+4, fmt.Sprintf("峰值 %.0f ms（红色标记柱 = 丢包）", maxRTT), 10, p.TextMuted)
}

func drawSpeedSparkline(pt *ui.Painter, r ui.Rect, samples []float64, mode string, p Palette) {
	padX, padY := float32(12), float32(16)
	chartW := r.W - padX*2
	chartH := r.H - padY*2
	if chartW <= 4 || chartH <= 4 {
		return
	}
	for i := 0; i < 4; i++ {
		y := r.Y + padY + chartH*float32(i)/3.0
		pt.Line(r.X+padX, y, r.X+r.W-padX, y, 1, p.ChartGrid)
	}
	if len(samples) == 0 {
		hint := "点击「开始网速测试」实时绘制流式下行速率曲线（Mbps）"
		if mode == ops.SpeedModeServer {
			hint = "点击「开始网速测试」实测本机到管理服务端内网链路吞吐曲线（Mbps）"
		}
		pt.Text(r.X+padX, r.Y+r.H/2-6, hint, 11, p.TextMuted)
		return
	}

	maxMbps := 20.0
	for _, v := range samples {
		if v > maxMbps {
			maxMbps = v
		}
	}
	maxMbps = math.Ceil(maxMbps/20.0) * 20.0

	denom := float32(len(samples) - 1)
	if denom < 1 {
		denom = 1
	}
	pts := make([][2]float32, 0, len(samples))
	barW := chartW / float32(len(samples)+2)
	if barW > 14 {
		barW = 14
	}
	if barW < 3 {
		barW = 3
	}
	for i, v := range samples {
		x := r.X + padX + chartW*(float32(i)/denom)
		norm := float32(v / maxMbps)
		if norm > 1 {
			norm = 1
		}
		if norm < 0 {
			norm = 0
		}
		y := r.Y + padY + chartH*(1.0-norm)
		// 轻柔柱状底影增强吞吐曲线视觉层次
		barH := (r.Y + r.H - padY) - y
		if barH > 1 {
			pt.Fill(ui.Rect{X: x - barW/2, Y: y, W: barW, H: barH}, p.EmeraldBg, 2)
		}
		pts = append(pts, [2]float32{x, y})
	}
	if len(pts) >= 2 {
		pt.StrokePolyline(pts, 2.2, p.ChartLine)
	} else if len(pts) == 1 {
		pt.Fill(ui.Rect{X: pts[0][0] - 3, Y: pts[0][1] - 3, W: 6, H: 6}, p.ChartLine, 3)
	}
	pt.Text(r.X+padX, r.Y+4, fmt.Sprintf("峰值标尺 %.0f Mbps（采样 %d 点）", maxMbps, len(samples)), 10, p.TextMuted)
}

func firstOrFallback(items []string, def string) string {
	if len(items) > 0 && strings.TrimSpace(items[0]) != "" {
		return items[0]
	}
	return def
}

func renderMetricChip(ctx *ui.Context, p Palette, title, val string) {
	ui.Column(ctx).
		Grow(1).MinWidth(0).Padding(8, 8).Gap(2).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
		Children(func() {
			ui.Text(ctx, title).FontSize(10).TextColor(p.TextMuted).SingleLine()
			ui.Text(ctx, val).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
		})
}

func (c *Controller) renderServerSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：服务端接入配置 + 修改运维口令
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Gap(10).
			Children(func() {
				ui.Column(ctx).
					FillWidth().Padding(12, 14).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
					Children(func() {
						ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(ctx, iconServer).Size(14, 14).TextColor(p.Accent)
							ui.Text(ctx, "服务端接入与 HardwareUUID").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						})
						ui.Text(ctx, "HardwareUUID："+nonEmpty(snap.status.HardwareUUID, "--")).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")

						ui.Row(ctx).FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
							ui.TextInputBase(ctx, &c.serverURLInput).Placeholder("https://pc.example.com").Grow(1).MinWidth(0).FontSize(12).Label("服务端URL输入框")
						})
						ui.Row(ctx).FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
							ui.TextInputBase(ctx, &c.enrollTokenInput).Placeholder("注册口令 EnrollmentToken").Grow(1).MinWidth(0).FontSize(12).Label("注册口令输入框")
						})
						if snap.connectivityMsg != "" {
							ui.Text(ctx, snap.connectivityMsg).FontSize(10.5).TextColor(p.TextSecondary)
						}

						ui.Row(ctx).FillWidth().Gap(8).Children(func() {
							testBtn := ui.ButtonBase(ctx).
								Grow(1).Height(32).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("测试连通性")
							testBtn.Children(func() {
								ui.Text(ctx, "测试连通性").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
							})
							if testBtn.Clicked() {
								c.triggerTestConnectivity()
							}

							saveBtn := ui.ButtonBase(ctx).
								Grow(1).Height(32).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("保存服务器配置")
							saveBtn.Children(func() {
								ui.Text(ctx, "保存并重连").FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
							})
							if saveBtn.Clicked() {
								c.triggerSaveServerConfig()
							}
						})
					})

				ui.Column(ctx).
					FillWidth().Padding(12, 14).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "修改本地 IT 运维口令（PBKDF2-SHA256）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						ui.Row(ctx).FillWidth().Gap(6).Children(func() {
							ui.Row(ctx).Grow(1).MinWidth(0).Height(30).PaddingX(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
								ui.TextInputBase(ctx, &c.oldPasswordInput).Password().Placeholder("当前口令").Grow(1).MinWidth(0).FontSize(11.5).Label("旧口令输入框")
							})
							ui.Row(ctx).Grow(1).MinWidth(0).Height(30).PaddingX(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
								ui.TextInputBase(ctx, &c.newPasswordInput).Password().Placeholder("新口令").Grow(1).MinWidth(0).FontSize(11.5).Label("新口令输入框")
							})
							pwdBtn := ui.ButtonBase(ctx).
								Height(30).PaddingX(10).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("修改运维口令")
							pwdBtn.Children(func() {
								ui.Text(ctx, "更新").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
							})
							if pwdBtn.Clicked() {
								c.triggerChangePassword()
							}
						})
					})
			})

		// 右栏：最近运行日志（环形缓冲）
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(8).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(ctx, "最近运行日志（环形缓冲）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
					ui.Spacer(ctx)
					refBtn := ui.ButtonBase(ctx).Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).Label("刷新日志")
					refBtn.Children(func() {
						ui.Text(ctx, "刷新").FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
					})
					if refBtn.Clicked() {
						c.loadNavDataAsync(NavServer)
					}
				})

				ui.Scroll(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(8, 10).
					Gap(4).
					Radius(8).
					Background(p.InsetBg).
					Border(1, p.Border).
					Children(func() {
						if len(snap.logLines) == 0 {
							ui.Text(ctx, "暂无运行日志").FontSize(11).TextColor(p.TextMuted)
							return
						}
						for _, ln := range snap.logLines {
							ui.Text(ctx, ln).FontSize(10).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
						}
					})
			})
	})
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func fmtMs(v float64) string {
	if v <= 0 {
		return "--"
	}
	if v < 10 {
		return fmt.Sprintf("%.1f ms", v)
	}
	return fmt.Sprintf("%.0f ms", v)
}
