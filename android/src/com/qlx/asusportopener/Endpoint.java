package com.qlx.asusportopener;

class Endpoint {
    static int port(String value) {
        if (value == null || !value.trim().matches("[0-9]{1,5}"))
            throw new IllegalArgumentException("端口必须是 1 到 65535 的整数");
        int parsed = Integer.parseInt(value.trim());
        if (parsed < 1 || parsed > 65535) throw new IllegalArgumentException("端口必须是 1 到 65535 的整数");
        return parsed;
    }
    static String host(String value) {
        String h = value == null ? "" : value.trim().toLowerCase(java.util.Locale.ROOT);
        if (h.startsWith("[") && h.endsWith("]")) h = h.substring(1,h.length()-1);
        if (h.length() > 253 || !h.matches("[a-z0-9][a-z0-9.:%_-]*|::[a-z0-9.:%_-]*"))
            throw new IllegalArgumentException("输入路由器的 IP 地址或主机名，不要附加协议和端口");
        return h;
    }
    static String command(String operation, int port, boolean persistent) {
        if ("probe".equals(operation)) return "sh -s -- probe";
        if (port < 1 || port > 65535) throw new IllegalArgumentException("端口超出范围");
        if ("query".equals(operation)) return "sh -s -- query " + port;
        if ("open".equals(operation)) return "sh -s -- open " + port + (persistent ? " persistent" : " temporary");
        throw new IllegalArgumentException("未知操作");
    }
}
