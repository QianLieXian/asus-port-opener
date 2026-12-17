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
    static String command(String operation, int port, boolean persistent, String protocol) {
        if ("probe".equals(operation)) return "sh -s -- probe";
        if ("query".equals(operation)) return "sh -s -- query-all";
        if (port < 1 || port > 65535) throw new IllegalArgumentException("端口超出范围");
        if ("open".equals(operation)) return "sh -s -- open " + port + (persistent ? " persistent " : " temporary ") + protocol(protocol);
        throw new IllegalArgumentException("未知操作");
    }
    static String protocol(String value) {
        if ("tcp".equals(value)||"udp".equals(value)) return value;
        throw new IllegalArgumentException("协议必须是 TCP 或 UDP");
    }
    static String close(java.util.Collection<String> rules){
        if(rules.isEmpty()||rules.size()>128)throw new IllegalArgumentException("每次选择 1–128 个端口");
        StringBuilder out=new StringBuilder("sh -s -- close");
        java.util.HashSet<String> unique=new java.util.HashSet<>();
        for(String rule:rules){
            if(!rule.matches("(tcp|udp):[0-9]{1,5}"))throw new IllegalArgumentException("无效端口规则");
            int split=rule.indexOf(':');
            String canonical=protocol(rule.substring(0,split))+":"+port(rule.substring(split+1));
            if(!unique.add(canonical))throw new IllegalArgumentException("存在重复端口");
            out.append(' ').append(canonical);
        }
        return out.toString();
    }
}
