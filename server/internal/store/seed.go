package store

import (
	"fmt"

	"github.com/pcmanager/pcmanager-server/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm/clause"
)

// DefaultPermissions returns the complete 29-item 3-level RBAC permission catalog.
func DefaultPermissions() []model.Permission {
	return []model.Permission{
		// Dashboard
		{Code: "dashboard:view", Name: "查看运营总览", Module: "dashboard", Type: "menu", SortOrder: 10, Description: "访问运营大盘与核心运行指标"},

		// Devices & Wall & Remote
		{Code: "device:list", Name: "查看设备台账", Module: "device", Type: "menu", SortOrder: 100, Description: "查看授权分组内的电脑设备列表"},
		{Code: "device:detail", Name: "查看设备详情", Module: "device", Type: "button", ParentCode: "device:list", SortOrder: 110, Description: "查看单机硬件清单、磁盘、命令历史与 MCMS 资产信息"},
		{Code: "device:edit", Name: "编辑设备信息", Module: "device", Type: "button", ParentCode: "device:list", SortOrder: 120, Description: "修改设备分组、备注、标签与升级通道"},
		{Code: "device:delete", Name: "删除设备", Module: "device", Type: "button", ParentCode: "device:list", SortOrder: 130, Description: "停用、恢复或永久删除设备记录"},
		{Code: "device:command", Name: "下发远程命令", Module: "device", Type: "button", ParentCode: "device:list", SortOrder: 140, Description: "向在线 PC 下发远程命令、同步或脚本指令"},
		{Code: "device:wall:view", Name: "查看仿真设备墙", Module: "device", Type: "menu", ParentCode: "device:list", SortOrder: 150, Description: "浏览 16:10 仿真 PC 设备墙与快照状态"},
		{Code: "device:wall:capture", Name: "抓拍设备墙快照", Module: "device", Type: "button", ParentCode: "device:wall:view", SortOrder: 160, Description: "对单机或全墙触发实时屏幕缩略图抓拍"},
		{Code: "device:remote:observe", Name: "远程桌面只读观察", Module: "device", Type: "button", ParentCode: "device:list", SortOrder: 170, Description: "建立 Smux 实时桌面观察流（不可操作键鼠）"},
		{Code: "device:remote:control", Name: "远程桌面键鼠控制", Module: "device", Type: "button", ParentCode: "device:remote:observe", SortOrder: 180, Description: "接管远端电脑鼠标、键盘与剪贴板（客户端显示被控警示条）"},
		{Code: "group:manage", Name: "管理设备分组", Module: "device", Type: "menu", SortOrder: 190, Description: "增删改部门/职场设备分组与绑定审计策略"},
		{Code: "enrollment:manage", Name: "管理新机注册口令", Module: "device", Type: "menu", SortOrder: 200, Description: "签发注册口令与生成 PowerShell 一键静默装机脚本"},

		// Audit Policies & Shots
		{Code: "audit:policy:manage", Name: "管理审计策略", Module: "audit", Type: "menu", SortOrder: 250, Description: "配置定时或敏感窗口触发截屏策略"},
		{Code: "audit:shot:view", Name: "查看审计截屏", Module: "audit", Type: "menu", SortOrder: 260, Description: "浏览、检索或清理合规审计截屏画廊"},

		// WeChat Digital Assets
		{Code: "wechat:account:view", Name: "查看受管微信号", Module: "wechat", Type: "menu", SortOrder: 300, Description: "查看已采集的公司微信受管号列表"},
		{Code: "wechat:account:manage", Name: "管理受管微信号", Module: "wechat", Type: "button", ParentCode: "wechat:account:view", SortOrder: 310, Description: "编辑受管号销售归属备注、触发远程同步与删除"},
		{Code: "wechat:contact:view", Name: "查看去重客户与撞单", Module: "wechat", Type: "menu", SortOrder: 320, Description: "查看全公司去重客户库、撞单客户与身份变更记录"},
		{Code: "wechat:contact:manage", Name: "管理客户标签与等级", Module: "wechat", Type: "button", ParentCode: "wechat:contact:view", SortOrder: 330, Description: "新建/编辑/批量维护客户等级、管理标签与删除"},
		{Code: "wechat:chat:view", Name: "查看按需聊天与语音", Module: "wechat", Type: "button", ParentCode: "wechat:contact:view", SortOrder: 340, Description: "按需触发同步与查看聊天记录、图片和 SILK 语音"},
		{Code: "wechat:key:view", Name: "查看托管解密密钥", Module: "wechat", Type: "menu", SortOrder: 350, Description: "审计 AES-256-GCM 托管的微信数据库密钥状态"},
		{Code: "wechat:ai:use", Name: "使用 AI 会话概览", Module: "wechat", Type: "button", ParentCode: "wechat:chat:view", SortOrder: 360, Description: "调用 OpenAI 兼容模型生成销售会话摘要"},

		// OTA
		{Code: "ota:release:manage", Name: "管理客户端版本库", Module: "ota", Type: "menu", SortOrder: 400, Description: "上传客户端安装包、同步 GitHub Release、激活通道版本与配置自动策略"},
		{Code: "ota:push:execute", Name: "执行 OTA 灰度推送", Module: "ota", Type: "button", ParentCode: "ota:release:manage", SortOrder: 410, Description: "向指定设备或分组推送升级并监控熔断状态"},

		// Integration
		{Code: "integration:mcms:manage", Name: "MCMS V5 固定资产对接", Module: "integration", Type: "menu", SortOrder: 500, Description: "配置 MCMS V5 凭据、测试连通性与执行固定资产对账"},
		{Code: "integration:openapi:manage", Name: "对外 OpenAPI 密钥管理", Module: "integration", Type: "menu", SortOrder: 510, Description: "创建/禁用/轮换对外 ak_/sk_ 密钥与查看调用日志"},

		// System
		{Code: "system:user:manage", Name: "用户账号管理", Module: "system", Type: "menu", SortOrder: 600, Description: "增删改后台用户账号、重置密码与分配角色"},
		{Code: "system:role:manage", Name: "角色与数据范围管理", Module: "system", Type: "menu", SortOrder: 610, Description: "管理角色权限树与按设备分组的行级 DataScope"},
		{Code: "system:audit:view", Name: "查看操作审计日志", Module: "system", Type: "menu", SortOrder: 620, Description: "查询全平台敏感操作审计流水"},
		{Code: "system:backup:manage", Name: "数据备份与系统维护", Module: "system", Type: "menu", SortOrder: 630, Description: "在线热备份数据库、下载备份文件与查看运行态"},
	}
}

type presetRoleSpec struct {
	Code        string
	Name        string
	Description string
	DataScope   string
	Perms       []string
}

// Seed idempotently initializes permissions, 4 preset roles, default admin, default group,
// default enrollment token, and default audit policy.
func (s *Store) Seed() error {
	db := s.DB

	// 1. Seed 29 permissions
	perms := DefaultPermissions()
	allPermCodes := make([]string, 0, len(perms))
	for _, p := range perms {
		allPermCodes = append(allPermCodes, p.Code)
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "code"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "module", "type", "parent_code", "sort_order", "description"}),
		}).Create(&p).Error; err != nil {
			return fmt.Errorf("seed permission %s: %w", p.Code, err)
		}
	}

	// 2. Seed 4 preset roles: super_admin, it_ops, sales_auditor, viewer
	presetRoles := []presetRoleSpec{
		{
			Code:        "super_admin",
			Name:        "超级管理员",
			Description: "拥有全平台功能权限与全部分组设备数据访问权限",
			DataScope:   "all",
			Perms:       allPermCodes,
		},
		{
			Code:        "it_ops",
			Name:        "IT 运维工程师",
			Description: "负责电脑运维、仿真设备墙、远程桌面协助、OTA 升级与 MCMS 资产对账（不含微信敏感聊天与密钥权限）",
			DataScope:   "all",
			Perms: []string{
				"dashboard:view",
				"device:list", "device:detail", "device:edit", "device:delete", "device:command",
				"device:wall:view", "device:wall:capture", "device:remote:observe", "device:remote:control",
				"group:manage", "enrollment:manage",
				"audit:policy:manage", "audit:shot:view",
				"ota:release:manage", "ota:push:execute",
				"integration:mcms:manage", "integration:openapi:manage",
			},
		},
		{
			Code:        "sales_auditor",
			Name:        "数字资产审计员",
			Description: "按授权部门分组查看与管理微信受管号、客户撞单库、按需聊天记录及 AI 概览",
			DataScope:   "custom_groups",
			Perms: []string{
				"dashboard:view",
				"device:list", "device:detail",
				"wechat:account:view", "wechat:account:manage",
				"wechat:contact:view", "wechat:contact:manage",
				"wechat:chat:view", "wechat:ai:use",
			},
		},
		{
			Code:        "viewer",
			Name:        "只读巡检员",
			Description: "仅可浏览运营总览、设备列表与仿真 PC 设备墙（适用于机房大屏值守）",
			DataScope:   "all",
			Perms: []string{
				"dashboard:view",
				"device:list", "device:detail", "device:wall:view",
			},
		},
	}

	var superRole model.Role
	for _, spec := range presetRoles {
		var r model.Role
		err := db.Where("code = ?", spec.Code).First(&r).Error
		if err != nil {
			r = model.Role{
				Code:        spec.Code,
				Name:        spec.Name,
				Description: spec.Description,
				DataScope:   spec.DataScope,
				IsSystem:    true,
				Status:      1,
			}
			if err := db.Create(&r).Error; err != nil {
				return fmt.Errorf("seed role %s: %w", spec.Code, err)
			}
			for _, code := range spec.Perms {
				_ = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.RolePermission{
					RoleID:         r.ID,
					PermissionCode: code,
				}).Error
			}
		} else if spec.Code == "super_admin" {
			// Ensure super_admin always has every permission in catalog.
			for _, code := range spec.Perms {
				_ = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.RolePermission{
					RoleID:         r.ID,
					PermissionCode: code,
				}).Error
			}
		}
		if spec.Code == "super_admin" {
			superRole = r
		}
	}

	// 3. Default admin user (admin / admin123)
	var adminCount int64
	db.Model(&model.User{}).Where("username = ?", "admin").Count(&adminCount)
	if adminCount == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
		if err != nil {
			return fmt.Errorf("hash default admin password: %w", err)
		}
		admin := model.User{
			Username:        "admin",
			PasswordHash:    string(hash),
			PasswordChanged: false,
			DisplayName:     "系统管理员",
			Status:          1,
			IsSuperAdmin:    true,
			Remark:          "首次启动默认管理员，请登录后尽快修改密码",
		}
		if err := db.Create(&admin).Error; err != nil {
			return fmt.Errorf("seed admin user: %w", err)
		}
		_ = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.UserRole{
			UserID: admin.ID,
			RoleID: superRole.ID,
		}).Error
	}

	// 4. Default Audit Policy
	var defPolicy model.Policy
	if err := db.Where("name = ?", "默认审计策略").First(&defPolicy).Error; err != nil {
		defPolicy = model.Policy{
			Name:               "默认审计策略",
			Enabled:            true,
			ScreenshotInterval: 0,
			WatchWindows:       "",
			WatchInterval:      60,
			ImageQuality:       65,
			RetentionDays:      30,
			ActivityAudit:      true,
			ForceControlBanner: true,
			Remark:             "系统初始化默认策略（平时关闭定时截屏，远控接管自动显示客户端提示条）",
		}
		if err := db.Create(&defPolicy).Error; err != nil {
			return fmt.Errorf("seed default policy: %w", err)
		}
	}

	// 5. Default Device Group
	var defGroup model.DeviceGroup
	if err := db.Where("code = ?", "default").First(&defGroup).Error; err != nil {
		defGroup = model.DeviceGroup{
			Code:        "default",
			Name:        "默认分组",
			Description: "新接入办公电脑的默认归属分组",
			Color:       "#1677ff",
			PolicyID:    defPolicy.ID,
			SortOrder:   1,
		}
		if err := db.Create(&defGroup).Error; err != nil {
			return fmt.Errorf("seed default device group: %w", err)
		}
	}

	// 6. Default Enrollment Token
	var tokenCount int64
	db.Model(&model.EnrollmentToken{}).Count(&tokenCount)
	if tokenCount == 0 {
		tok := model.EnrollmentToken{
			Name:      "默认装机注册口令",
			Token:     "PCM-DEFAULT-ENROLL-2026",
			GroupID:   defGroup.ID,
			MaxUses:   0,
			Enabled:   true,
			Remark:    "系统初始化默认装机口令，生产环境建议按部门新建限次口令并停用此项",
			CreatedBy: "system",
		}
		if err := db.Create(&tok).Error; err != nil {
			return fmt.Errorf("seed enrollment token: %w", err)
		}
	}

	return nil
}
