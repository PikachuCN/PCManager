import { history } from '@umijs/max';
import { Button, Result } from 'antd';
import React from 'react';

const NotFoundPage: React.FC = () => (
  <Result
    status="404"
    title="404"
    subTitle="您访问的页面不存在或暂未开放权限。"
    extra={
      <Button type="primary" onClick={() => history.push('/dashboard')}>
        返回运营总览
      </Button>
    }
  />
);

export default NotFoundPage;
