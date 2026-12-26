import {
  KeyOutlined,
  LockOutlined,
  LogoutOutlined,
  SafetyCertificateOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { history, useModel } from '@umijs/max';
import { Avatar, Dropdown, Space, Tag, Tooltip, Typography } from 'antd';
import type { MenuProps } from 'antd';
import React, { useState } from 'react';
import { clearToken } from '@/services/api';
import ChangePasswordModal from './ChangePasswordModal';
import PasskeyModal from './PasskeyModal';

const RightContent: React.FC = () => {
  const { initialState, setInitialState } = useModel('@@initialState');
  const [pwdOpen, setPwdOpen] = useState(false);
  const [passkeyOpen, setPasskeyOpen] = useState(false);

  const user = initialState?.currentUser;
  const versionInfo = initialState?.versionInfo;

  const handleLogout = () => {
    clearToken();
    setInitialState((s) => ({ ...s, currentUser: undefined }));
    history.push('/user/login');
  };

  const menuItems: MenuProps['items'] = [
    {
      key: 'info',
      label: (
        <div style={{ padding: '4px 0', minWidth: 168 }}>
          <div style={{ fontWeight: 600 }}>{user?.displayName || user?.username}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            角色:{' '}
            {(user?.roles || [])
              .map((r: any) => (typeof r === 'string' ? r : r?.name || r?.code))
              .join(' / ') || '成员'}
          </Typography.Text>
        </div>
      ),
      disabled: true,
    },
    { type: 'divider' },
    {
      key: 'password',
      icon: <LockOutlined />,
      label: '修改登录密码',
      onClick: () => setPwdOpen(true),
    },
    {
      key: 'passkey',
      icon: <KeyOutlined />,
      label: 'Passkey 通行密钥',
      onClick: () => setPasskeyOpen(true),
    },
    { type: 'divider' },
    {
      key: 'logout',
      icon: <LogoutOutlined />,
      label: '退出登录',
      danger: true,
      onClick: handleLogout,
    },
  ];

  return (
    <Space size={14} style={{ paddingRight: 8 }}>
      <Tooltip
        title={
          <div>
            <div>PCManager 版本: {versionInfo?.version || 'v1.0.0'}</div>
            {versionInfo?.commit && <div>Commit: {versionInfo.commit}</div>}
            {versionInfo?.buildTime && <div>构建时间: {versionInfo.buildTime}</div>}
            {versionInfo?.dbDriver && <div>数据库引擎: {versionInfo.dbDriver}</div>}
          </div>
        }
      >
        <Tag
          color="processing"
          icon={<SafetyCertificateOutlined />}
          style={{ marginInlineEnd: 0, cursor: 'default', borderRadius: 999 }}
        >
          {versionInfo?.version || 'v1.0.0'}
        </Tag>
      </Tooltip>

      <Dropdown menu={{ items: menuItems }} placement="bottomRight" trigger={['click']}>
        <Space style={{ cursor: 'pointer', padding: '0 6px' }}>
          <Avatar size={28} icon={<UserOutlined />} style={{ backgroundColor: '#1677ff' }} />
          <span style={{ fontWeight: 500, fontSize: 13 }}>
            {user?.displayName || user?.username || '管理员'}
          </span>
        </Space>
      </Dropdown>

      <ChangePasswordModal open={pwdOpen} onClose={() => setPwdOpen(false)} />
      <PasskeyModal open={passkeyOpen} onClose={() => setPasskeyOpen(false)} />
    </Space>
  );
};

export default RightContent;
