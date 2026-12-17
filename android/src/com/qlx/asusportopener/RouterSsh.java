package com.qlx.asusportopener;

import android.content.SharedPreferences;
import android.util.Base64;
import com.jcraft.jsch.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Arrays;

final class RouterSsh {
    interface Approval { boolean confirm(String fingerprint) throws Exception; }
    static final class Result {
        final int status; final String output;
        Result(int status, String output) { this.status=status; this.output=output; }
    }

    private final SharedPreferences prefs;
    private volatile Session active;
    private volatile boolean canceled;

    RouterSsh(SharedPreferences prefs) { this.prefs=prefs; }
    void cancel() { canceled=true; Session s=active; if(s!=null) s.disconnect(); }

    Result run(String host, int port, String user, byte[] secret, byte[] key, String command,
               byte[] script, Approval approval) throws Exception {
        JSch j = new JSch();
        String endpoint = "pin:"+host+":"+port;
        PinRepository pin = new PinRepository(prefs, endpoint, approval);
        j.setHostKeyRepository(pin);
        Session session = j.getSession(user,host,port);
        if (canceled) throw new InterruptedException();
        active=session;
        ChannelExec c = null;
        try {
            if (key != null) {
                j.addIdentity("selected", key, null, secret.length == 0 ? null : secret);
                session.setConfig("PreferredAuthentications", "publickey");
            } else {
                session.setPassword(secret);
                session.setConfig("PreferredAuthentications", "password");
            }
            session.setConfig("StrictHostKeyChecking","ask");
            session.setConfig("FingerprintHash","sha256");
            session.setUserInfo(pin);
            session.setServerAliveInterval(5000);
            session.setServerAliveCountMax(2);
            if(canceled) throw new InterruptedException();
            session.connect(8000);
            c=(ChannelExec) session.openChannel("exec");
            c.setCommand(command);
            c.setPty(false);
            c.setInputStream(new ByteArrayInputStream(script));
            InputStream out=c.getInputStream(), err=c.getErrStream();
            c.connect(8000);
            ByteArrayOutputStream data = new ByteArrayOutputStream();
            byte[] buf = new byte[4096];
            int outputLimit = command.equals("sh -s -- query-all")||command.startsWith("sh -s -- close ")?2*1024*1024:64*1024;
            long deadline = android.os.SystemClock.elapsedRealtime()+25000;
            while(!canceled) {
                drain(out,data,buf,outputLimit);
                drain(err,data,buf,outputLimit);
                if(c.isClosed() && out.available()==0 && err.available()==0)
                    return new Result(c.getExitStatus(), new String(data.toByteArray(),StandardCharsets.UTF_8));
                if(android.os.SystemClock.elapsedRealtime()>deadline) throw new IOException("路由器执行超时。若已提交开放操作，请先查询状态再重试。");
                Thread.sleep(35);
            }
            throw new InterruptedException();
        } finally {
            if(c!=null) c.disconnect();
            session.disconnect();
            active=null;
            j.removeAllIdentity();
            Arrays.fill(secret,(byte)0);
            if(key!=null) Arrays.fill(key,(byte)0);
        }
    }

    private static void drain(InputStream in, ByteArrayOutputStream out, byte[] b,int limit) throws IOException {
        int reads=0;
        while (in != null && in.available()>0 && reads++ < 64) {
            int n=in.read(b,0,Math.min(b.length,in.available())); if(n<=0) break;
            if(out.size()+n>limit) throw new IOException("路由器返回内容超出上限");
            out.write(b,0,n);
        }
    }

    // A single endpoint is pinned to its first explicitly approved public host key.
    // A changed key returns CHANGED; promptYesNo never allows replacing the pin.
    private static final class PinRepository implements HostKeyRepository, UserInfo {
        final SharedPreferences prefs; final String endpoint; final Approval approval;
        byte[] offered; boolean approved;
        PinRepository(SharedPreferences p,String endpoint,Approval approval) {
            this.prefs=p; this.endpoint=endpoint; this.approval=approval;
        }
        @Override public int check(String host, byte[] key) {
            offered=key.clone();
            String saved=prefs.getString(endpoint,null);
            if(saved==null) return NOT_INCLUDED;
            return MessageDigest.isEqual(Base64.decode(saved,Base64.NO_WRAP),key) ? OK : CHANGED;
        }
        @Override public boolean promptYesNo(String ignored) {
            if(offered==null || prefs.contains(endpoint)) return false;
            try {
                String hash=Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(offered),Base64.NO_WRAP|Base64.NO_PADDING);
                approved=approval.confirm("SHA256:"+hash);
                return approved;
            } catch(Exception e) { return false; }
        }
        @Override public void add(HostKey key, UserInfo ui) {
            if(approved && offered!=null && !prefs.contains(endpoint))
                prefs.edit().putString(endpoint,Base64.encodeToString(offered,Base64.NO_WRAP)).commit();
        }
        @Override public void remove(String host,String type) {}
        @Override public void remove(String host,String type,byte[] key) {}
        @Override public String getKnownHostsRepositoryID() {return "Pinned ASUS SSH host keys";}
        @Override public HostKey[] getHostKey(){return new HostKey[0];}
        @Override public HostKey[] getHostKey(String host,String type){return new HostKey[0];}
        @Override public String getPassphrase(){return null;}
        @Override public String getPassword(){return null;}
        @Override public boolean promptPassphrase(String message){return false;}
        @Override public boolean promptPassword(String message){return false;}
        @Override public void showMessage(String ignored) {}
    }
}
