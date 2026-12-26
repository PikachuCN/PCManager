import { defineConfig } from '@umijs/max';

export default defineConfig({
  title: 'PCManager 企业电脑运维与数字资产平台',
  antd: {
    configProvider: {},
  },
  access: {},
  model: {},
  initialState: {},
  request: {},
  mock: false,
  hash: true,
  esbuildMinifyIIFE: true,
  outputPath: 'dist',
  layout: {
    title: 'PCManager',
    locale: false,
  },
  proxy: {
    '/api': {
      target: 'http://127.0.0.1:5000',
      changeOrigin: true,
      ws: true,
    },
  },
  routes: [
    {
      path: '/user/login',
      layout: false,
      component: './User/Login',
    },
    {
      path: '/login',
      redirect: '/user/login',
    },
    {
      path: '/remote/desktop/:id',
      layout: false,
      hideInMenu: true,
      component: './Remote/Desktop',
      access: 'canRemoteObserve',
    },
    { path: '/', redirect: '/dashboard' },

    // ===== 运营总览 =====
    {
      name: '运营总览',
      path: '/dashboard',
      icon: 'DashboardOutlined',
      component: './Dashboard',
      access: 'canViewDashboard',
    },

    // ===== 电脑设备中心（静态子路由前置 + 详情独立前缀，彻底杜绝菜单选中冲突） =====
    {
      name: '电脑设备中心',
      path: '/devices',
      icon: 'DesktopOutlined',
      routes: [
        { path: '/devices', redirect: '/devices/wall' },
        {
          name: '仿真设备墙',
          path: '/devices/wall',
          component: './Devices/Wall',
          access: 'canViewWall',
        },
        {
          name: '设备台账',
          path: '/devices/list',
          component: './Devices/List',
          access: 'canViewDevice',
        },
        {
          name: '新机一键入库',
          path: '/devices/provision',
          component: './Devices/Provision',
          access: 'canManageEnrollment',
        },
        {
          name: '设备分组',
          path: '/devices/groups',
          component: './Devices/Groups',
          access: 'canManageGroup',
        },
        {
          name: '设备详情',
          path: '/devices/detail/:id',
          component: './Devices/Detail',
          hideInMenu: true,
          access: 'canViewDeviceDetail',
        },
      ],
    },

    // ===== 行为审计 =====
    {
      name: '审计策略与截屏',
      path: '/audit',
      icon: 'SafetyCertificateOutlined',
      routes: [
        { path: '/audit', redirect: '/audit/policies' },
        {
          name: '审计策略配置',
          path: '/audit/policies',
          component: './Audit/Policies',
          access: 'canManageAuditPolicy',
        },
        {
          name: '审计截屏画廊',
          path: '/audit/shots',
          component: './Audit/Shots',
          access: 'canViewAuditShot',
        },
      ],
    },

    // ===== 微信数字资产中心 =====
    {
      name: '微信数字资产',
      path: '/wechat',
      icon: 'WechatOutlined',
      routes: [
        { path: '/wechat', redirect: '/wechat/contacts' },
        {
          name: '受管微信号',
          path: '/wechat/accounts',
          component: './Wechat/Accounts',
          access: 'canViewWxAccount',
        },
        {
          name: '去重客户库',
          path: '/wechat/contacts',
          component: './Wechat/Contacts',
          access: 'canViewWxContact',
        },
        {
          name: '活动与 UIA 名录',
          path: '/wechat/activities',
          component: './Wechat/Activities',
          access: 'canViewWxContact',
        },
        {
          name: '托管解密密钥',
          path: '/wechat/keys',
          component: './Wechat/Keys',
          access: 'canViewWxKey',
        },
      ],
    },

    // ===== OTA 版本中心 =====
    {
      name: 'OTA 版本中心',
      path: '/ota',
      icon: 'CloudUploadOutlined',
      routes: [
        { path: '/ota', redirect: '/ota/releases' },
        {
          name: '版本发布与推送',
          path: '/ota/releases',
          component: './Ota/Releases',
          access: 'canViewOta',
        },
      ],
    },

    // ===== 资产与开放平台 =====
    {
      name: '资产与开放平台',
      path: '/integration',
      icon: 'ApiOutlined',
      routes: [
        { path: '/integration', redirect: '/integration/mcms' },
        {
          name: 'MCMS V5 固定资产',
          path: '/integration/mcms',
          component: './Integration/Mcms',
          access: 'canManageMcms',
        },
        {
          name: '开放平台 OpenAPI',
          path: '/integration/openapi',
          component: './Integration/OpenApi',
          access: 'canManageOpenApi',
        },
      ],
    },

    // ===== 系统与权限管理 =====
    {
      name: '系统与权限',
      path: '/system',
      icon: 'SettingOutlined',
      routes: [
        { path: '/system', redirect: '/system/users' },
        {
          name: '用户管理',
          path: '/system/users',
          component: './System/Users',
          access: 'canManageUser',
        },
        {
          name: '角色与数据范围',
          path: '/system/roles',
          component: './System/Roles',
          access: 'canManageRole',
        },
        {
          name: '客户端品牌定制',
          path: '/system/branding',
          component: './System/Branding',
          access: 'canManageBranding',
        },
        {
          name: '审计日志与备份',
          path: '/system/logs',
          component: './System/Logs',
          access: 'canViewSystemLogs',
        },
      ],
    },

    { path: '*', layout: false, component: './404' },
  ],
  npmClient: 'npm',
});
