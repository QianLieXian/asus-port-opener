# 华硕路由器端口开放器

通过 SSH 给自己的华硕路由器管理本机 IPv4 TCP／UDP 放行规则。填完直接点 **开放**，无需先测试连接；也可以只点 **查询**，不更改防火墙。

**[下载正式版（Windows EXE / Android APK）](https://github.com/QianLieXian/asus-port-opener/releases/latest)**

## 使用

1. 在路由器设置中启用 **仅 LAN 的 SSH**，手机或电脑连到能访问路由器的网络。
2. 默认 `192.168.50.1:1025`。如果你的路由器还用标准 SSH 端口，请填 `22`。如你平时运行 `ssh -p 1025 admin@192.168.50.1`，就把 SSH 端口填 `1025`、用户名填 `admin`。支持密码或 OpenSSH 私钥及其口令。
3. 填目标端口（1–65535），选 TCP 或 UDP，再选 **临时开放**（默认）或 **永久开放**，点 **开放**。首次接入要核对 SSH 主机指纹，再确认连接；之后指纹有变会拒绝。
4. **查询全部端口**无需填目标端口。它只读列出当前 IPv4 INPUT 及关联链中明确按 TCP/UDP 目标端口放行的规则，包括端口范围、多端口列表及规则原文，不限于本工具创建的规则。宽泛放行、连接状态、规则顺序和来源限制不能换算成固定的「公网可达端口」；这里不扫描监听服务、不查询 IPv6 或 NAT 端口转发。单次开放后的结果仍会显示对应端口是否写入开机规则；再次临时开放不会取消原来的开机配置。

查询结果支持全部／TCP／UDP 筛选，也可以按端口、协议、规则链搜索。勾选一条或多条，或全选当前筛选下由工具管理的规则，再确认批量关闭（一次最多 128 条）。Windows 结果窗可最大化；Android 为整页列表。

**关闭只撤销本工具写入且带有管理标记的精确规则**，并删除对应的自启行（先备份）。华硕、官改、梅林固件规则、第三方规则、旧版无标记规则及 SSH 保护端口不允许批量删除。关闭不会新增 DROP 规则或停止服务。尤其当 INPUT 默认策略为 ACCEPT，或还有别的规则放行时，撤销后端口仍可能可达。

**临时**只插入运行中的规则，防火墙重载或路由器重启后可能消失。**永久**还向 `/jffs/scripts/firewall-start` 加一条带标记的规则，启用 `jffs2_scripts`，保留原脚本并在写入前备份。它依赖支持 JFFS 用户脚本的 Merlin / GNUton 或兼容固件；普通原厂固件不保证支持。程序不会更改 SSH 设置、清空防火墙或关掉防火墙。

### 持久保存时报 mktemp 不存在

v1.2.1 不需要 `mktemp`。它用 `mkdir` 在同一个 JFFS 文件系统内创建私有目录，原启动脚本会保留为目录中的 `.bak`，新版通过语法检查后才替换。无法创建目录或备份时会停止，不会插入新的放行规则。

### 输出包含 Invalid switch 或 sh: invalid option -- n

v1.2.2 使用绝对路径调用经过自检的系统 shell，仅检查语法、不执行开机脚本。已有持久规则再次提交时也会检查；不会删改手写的 AudioShare 等第三方规则。查询显示持久保存只代表配置存在，并不证明路由器已经重启并成功执行它。

### 这不是 NAT 端口转发

操作的是路由器本机 `iptables INPUT`，不是把公网流量转到局域网电脑。放行规则不限制来源接口；若 WAN 可达且路由器相应端口有服务监听，该服务也可能暴露。不要借此把路由器 SSH 或管理页暴露到公网。若要把公网流量转发给内网 Windows 服务，用 [华硕虚拟服务器 / 端口转发](https://www.asus.com/support/faq/1037906/) 并确认 Windows 自身防火墙及上游网络条件。

### 私钥和主机指纹

密码、私钥内容和私钥口令不会被保存或上传；主机指纹保存在本地。不要在不可信网络上盲目同意首次指纹；路由器换机或重置后，独立核实新指纹，再处理旧记录。Windows 的指纹目录是 `%AppData%\ASUS-Port-Opener\host-keys`。Android 的指纹保存在应用私有数据，清除应用数据会清除记录。PuTTY 的 PPK 文件需先转换为 OpenSSH 格式。

### SSH 权限与 iptables 检查

工具会补齐常见系统路径并查找可执行的 `iptables`。v1.0.2 优先读取 Linux 报告的有效 UID，兼容固件未提供独立 `id` 命令的情形。确认为非 root 或无法判断时均不会修改防火墙。若仍报错，可以在 PowerShell 中先运行 `ssh -p 1025 qlx@192.168.50.1`，登录后执行以下只读命令（将账号与地址替换成你的设置）：

```sh
echo "$PATH"
while read -r key real effective rest; do
  case "$key" in Uid:) printf '有效 UID: %s\n' "$effective"; break;; esac
done < /proc/self/status
ls -l /sbin/iptables /usr/sbin/iptables /bin/iptables /usr/bin/iptables
iptables --version
```

如果固件确实没有 IPv4 iptables，本工具不会自动改用 nftables 或修改防火墙。

## 构建与检查

- Windows x64：`sh windows/build.sh`，正式版使用 Go 1.27.5；最低编译版本见 `windows/go.mod`。无须在运行端安装 Python、Java 或 .NET。
- Android：见 [Android 构建说明](android/BUILD.md)。发布包最低支持 Android 5.0；运行端无需额外运行环境。安装不经应用商店的 APK 时，需要允许当前文件管理器安装未知应用。Windows EXE 没有代码签名，可能看到 SmartScreen 提示；可先核对发布页 SHA-256。
- 防火墙脚本：在 Linux 运行 `sh tests/router_mock.sh`。测试不会读取真实设备或修改系统防火墙。
- 为路由器重启恢复写入了正确的钩子，实际型号与固件仍须真机验证。项目不隶属于 ASUS。

固件参考：[Asuswrt-Merlin 用户脚本](https://github.com/RMerl/asuswrt-merlin.ng/wiki/User-scripts) · [GNUton 兼容机型](https://gnuton.asuswrt-merlin.net/firmware/)。
