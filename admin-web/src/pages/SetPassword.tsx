import { useState } from "react";
import { useNavigate } from "react-router";
import { App, Button, Card, Form, Input } from "antd";
import { post } from "../api/client";

// 首登强制设密页（0009）：临时密码登录后由路由守卫强制进入，设新密码成功才放行进后台。
// 提示文案明确当前是"临时密码"，新密码不少于 6 位；成功即清除标记并进入工作台。
export default function SetPassword() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const [loading, setLoading] = useState(false);

  const onFinish = async ({ new_password, confirm }: { new_password: string; confirm: string }) => {
    if (new_password !== confirm) {
      message.error("两次输入不一致");
      return;
    }
    setLoading(true);
    try {
      await post("/auth/set-password", { new_password });
      sessionStorage.removeItem("mutag_must_set_password");
      message.success("密码已设置，欢迎使用");
      nav("/");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  return (
    <div style={{ minHeight: "100vh", display: "flex", alignItems: "center", justifyContent: "center", background: "#F5F7FA" }}>
      <Card style={{ width: 380 }}>
        <div style={{ textAlign: "center", fontSize: 18, fontWeight: 600, marginBottom: 8 }}>设置您的登录密码</div>
        <div style={{ textAlign: "center", color: "#9ca3af", fontSize: 12, marginBottom: 24 }}>
          当前使用的是管理员预置的临时密码，请设置您自己的密码后继续
        </div>
        <Form onFinish={onFinish}>
          <Form.Item name="new_password" rules={[{ required: true, message: "请输入新密码" }, { min: 6, message: "至少 6 位" }]}>
            <Input.Password placeholder="新密码（至少 6 位）" autoFocus />
          </Form.Item>
          <Form.Item name="confirm" rules={[{ required: true, message: "请再次输入新密码" }]}>
            <Input.Password placeholder="确认新密码" />
          </Form.Item>
          <Button type="primary" htmlType="submit" block loading={loading}>
            设置密码并进入
          </Button>
        </Form>
      </Card>
    </div>
  );
}
