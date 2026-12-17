package com.qlx.asusportopener;

import android.app.*;
import android.content.*;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.*;
import android.text.InputType;
import android.view.*;
import android.widget.*;
import java.io.*;
import java.nio.*;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.concurrent.*;

public final class MainActivity extends Activity {
    private static final int INK=0xff132a27, SECOND=0xff4c6460, TEAL=0xff146e5f, BORDER=0xffd5e4e1;
    private final ExecutorService worker=Executors.newSingleThreadExecutor();
    private EditText host, sshPort, user, secret, targetPort;
    private TextView status, detail, keyLabel;
    private Button open, query, probe, keyPicker;
    private Switch persist;
    private Uri keyUri;
    private RouterSsh running;
    private volatile boolean destroyed;
    private boolean busy;
    private LinearLayout form;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        ScrollView scroll=new ScrollView(this); scroll.setFillViewport(true); scroll.setBackgroundColor(0xfff1f6f5);
        FrameLayout center=new FrameLayout(this);
        form=new LinearLayout(this); form.setOrientation(LinearLayout.VERTICAL);
        FrameLayout.LayoutParams fit=new FrameLayout.LayoutParams(-1,-2,Gravity.TOP|Gravity.CENTER_HORIZONTAL);
        int portrait=Math.min(getResources().getDisplayMetrics().widthPixels,dp(640));
        fit.width=portrait; center.addView(form,fit); scroll.addView(center);
        form.setPadding(dp(18),dp(18),dp(18),dp(22));
        setContentView(scroll);
        if(android.os.Build.VERSION.SDK_INT>=35) {
            scroll.setOnApplyWindowInsetsListener((view,insets)-> {
                android.graphics.Insets bars=insets.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout());
                view.setPadding(bars.left,bars.top,bars.right,bars.bottom);
                return insets;
            });
        }

        LinearLayout hero=new LinearLayout(this); hero.setOrientation(LinearLayout.VERTICAL);
        GradientDrawable heroBg=new GradientDrawable(GradientDrawable.Orientation.TL_BR,new int[]{0xff112d2a,0xff176456});
        heroBg.setCornerRadius(dp(24)); hero.setBackground(heroBg); hero.setPadding(dp(19),dp(17),dp(19),dp(19));
        add(form,hero,0);
        TextView brand=label("ASUS ROUTER  /  SSH",12,0xfface6da); brand.setLetterSpacing(.08f); add(hero,brand,0);
        add(hero,heavy("路由端口助手",27,0xffffffff),6);
        add(hero,label("查状态，或一键放行路由器自身的 TCP 端口。",14,0xffd5eee8),6);

        LinearLayout conn=panel("路由器连接",form,13);
        host=field(conn,"地址","192.168.50.1",InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_URI);
        sshPort=field(conn,"SSH 端口","1025",InputType.TYPE_CLASS_NUMBER);
        user=field(conn,"SSH 用户名","",InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD);
        secret=field(conn,"SSH 密码","",InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_PASSWORD);
        keyLabel=label("当前使用密码认证",12,SECOND); add(conn,keyLabel,7);
        keyPicker=button("选择私钥文件",false); add(conn,keyPicker,5);
        keyPicker.setOnClickListener(v->{
            if(keyUri!=null){keyUri=null; setKeyMode(); return;}
            Intent i=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
            try { startActivityForResult(i,37); }
            catch(ActivityNotFoundException e){status.setText("此设备没有文件选择器");}
        });

        LinearLayout action=panel("端口操作",form,13);
        targetPort=field(action,"目标 TCP 端口","28000",InputType.TYPE_CLASS_NUMBER);
        persist=new Switch(this); persist.setText("写入持久规则"); persist.setTextColor(INK); persist.setChecked(false);
        persist.setSaveEnabled(false);
        add(action,persist,7);
        add(action,label("默认临时放行；持久模式需路由器启用 JFFS 自定义脚本。不是局域网设备的端口转发。",12,SECOND),5);
        open=button("连接并开放 TCP 端口",true); add(action,open,10);
        LinearLayout buttons=new LinearLayout(this); buttons.setOrientation(LinearLayout.HORIZONTAL); add(action,buttons,7);
        query=button("查询全部端口",false); probe=button("测试 SSH",false);
        buttons.addView(query,new LinearLayout.LayoutParams(0,dp(47),1));
        LinearLayout.LayoutParams split=new LinearLayout.LayoutParams(0,dp(47),1); split.leftMargin=dp(8); buttons.addView(probe,split);
        open.setOnClickListener(v->run("open")); query.setOnClickListener(v->run("query")); probe.setOnClickListener(v->run("probe"));

        LinearLayout result=panel("运行结果",form,13);
        status=heavy("等待操作",17,INK); add(result,status,0);
        detail=label("首次连接需核对 SSH 主机指纹。密码和私钥不会保存。",13,SECOND);
        detail.setTextIsSelectable(true); add(result,detail,6);
        add(form,label("仅对自己有权管理的路由器操作。请只放行需要的端口。",12,SECOND),13);
    }

    @Override protected void onActivityResult(int request,int result,Intent data) {
        super.onActivityResult(request,result,data);
        if(request==37 && result==RESULT_OK && data!=null && data.getData()!=null) {
            keyUri=data.getData();
            setKeyMode();
        }
    }

    private void setKeyMode(){
        if(secret==null)return;
        secret.getText().clear();
        secret.setHint(keyUri==null?"SSH 密码":"私钥口令（可留空）");
        keyLabel.setText(keyUri==null?"当前使用密码认证":"已选择私钥（仅本次会话使用）");
        keyPicker.setText(keyUri==null?"选择私钥文件":"清除私钥，使用密码");
    }

    private void run(String operation) {
        if(busy || destroyed) return;
        final String router, username, command;
        final int port, servicePort;
        try {
            router=Endpoint.host(host.getText().toString()); port=Endpoint.port(sshPort.getText().toString());
            username=user.getText().toString().trim();
            if(username.isEmpty()||username.length()>128) throw new IllegalArgumentException("请输入路由器的 SSH 用户名");
            servicePort="open".equals(operation)?Endpoint.port(targetPort.getText().toString()):0;
            command=Endpoint.command(operation,servicePort,persist.isChecked());
            if(keyUri==null && secret.length()==0) throw new IllegalArgumentException("请输入 SSH 密码，或选择私钥文件");
        }catch(IllegalArgumentException e){report("请检查输入",e.getMessage());return;}
        final boolean permanent=persist.isChecked();
        if("open".equals(operation) && permanent) {
            new AlertDialog.Builder(this).setTitle("写入持久开放规则？")
                .setMessage("将开放 TCP "+servicePort+"，并写入启动脚本；路由器重启后仍可能保持开放。")
                .setNegativeButton("取消",null).setPositiveButton("确定开放",(d,w)->start(router,port,username,operation,command,servicePort)).show();
        } else start(router,port,username,operation,command,servicePort);
    }

    private void start(String router,int port,String username,String operation,String command,int servicePort){
        if(busy || destroyed)return;
        final Uri selected=keyUri;
        final char[] chars=new char[secret.length()];
        secret.getText().getChars(0,chars.length,chars,0);
        ByteBuffer encoded=StandardCharsets.UTF_8.encode(CharBuffer.wrap(chars));
        final byte[] password=new byte[encoded.remaining()]; encoded.get(password);
        if(encoded.hasArray()) Arrays.fill(encoded.array(),(byte)0);
        Arrays.fill(chars,'\0'); secret.getText().clear();
        setBusy(true); report("正在连接…",router+":"+port);
        RouterSsh client=new RouterSsh(getSharedPreferences("router-host-pins",MODE_PRIVATE)); running=client;
        worker.execute(()->{
            byte[] privateKey=null;
            try {
                if(selected!=null) privateKey=load(getContentResolver().openInputStream(selected),128*1024);
                byte[] script=load(getAssets().open("router.sh"),128*1024);
                RouterSsh.Result result=client.run(router,port,username,password,privateKey,command,script,
                        fingerprint->confirmFingerprint(router,port,fingerprint));
                String raw=result.output.replaceAll("[\\p{Cntrl}&&[^\\n\\r\\t]]","").trim();
                main(()->render(operation,servicePort,result.status,raw));
            }catch(Exception e) {
                String cause=e.getMessage()==null?e.getClass().getSimpleName():e.getMessage();
                if(cause.toLowerCase(java.util.Locale.ROOT).contains("hostkey has been changed"))
                    cause="主机密钥已改变，连接已拒绝。请在路由器侧核实，不能在这里覆盖原记录。";
                final String safe=cause;
                main(()->report("操作未确认成功",safe));
            }finally {
                Arrays.fill(password,(byte)0); if(privateKey!=null)Arrays.fill(privateKey,(byte)0);
                main(()->{running=null; setBusy(false);});
            }
        });
    }

    private boolean confirmFingerprint(String router,int port,String fingerprint)throws Exception {
        CountDownLatch decided=new CountDownLatch(1);
        final boolean[] answer={false};
        main(()->{
            if(isFinishing()){decided.countDown();return;}
            AlertDialog dialog=new AlertDialog.Builder(this).setTitle("核对 SSH 主机指纹")
                .setMessage(router+":"+port+"\n\n"+fingerprint+"\n\n请在可信设备上核对真实指纹。只有确认一致才继续。")
                .setNegativeButton("拒绝",(d,w)->decided.countDown())
                .setPositiveButton("一致，继续",(d,w)->{answer[0]=true;decided.countDown();})
                .setOnCancelListener(d->decided.countDown()).create();
            dialog.show();
            new Handler(Looper.getMainLooper()).postDelayed(()->{if(dialog.isShowing())dialog.cancel();},60000);
        });
        return decided.await(63,TimeUnit.SECONDS)&&answer[0];
    }

    private void render(String operation,int p,int code,String raw){
        if(code!=0){report("路由器返回错误 · "+code,raw.isEmpty()?"没有返回详细信息。":raw);return;}
        if("probe".equals(operation)){
            boolean ok=match(raw,"CONNECTED","1");
            report(ok?"SSH 已连接":"SSH 返回未确认",raw);
            return;
        }
        if("query".equals(operation)) {
            String normalized=raw.replace("\r\n","\n");
            String start="QUERY_ALL=1\n", end="\nQUERY_ALL_END=1";
            int from=normalized.indexOf(start);
            int to=from<0?-1:normalized.indexOf(end,from+start.length());
            if(to<=from+start.length()) {report("未收到完整的端口列表",raw);return;}
            report("全部入站放行规则","仅列出 IPv4 INPUT 及关联链中明确指定目标端口的放行规则；不代表公网可达。规则顺序、来源和接口可能影响结果。\n\n"+normalized.substring(from+start.length(),to));
            return;
        }
        String live=value(raw,"LIVE");
        String persisted=value(raw,"PERSISTENT");
        boolean consistent=Integer.toString(p).equals(value(raw,"PORT"));
        if(!consistent || (!"1".equals(live)&&!"0".equals(live))){
            report("返回结果无法确认",raw); return;
        }
        String pstate="1".equals(persisted)?"已写入启动规则":"0".equals(persisted)?"没有持久规则":"disabled".equals(persisted)?"持久功能不可用":"未知";
        report(("1".equals(live)?"已开放":"未开放")+" · TCP "+p,"当前："+("1".equals(live)?"已放行":"未放行")+"\n持久："+pstate+(raw.isEmpty()?"":"\n\n"+raw));
    }
    private static boolean match(String raw,String key,String expected){return expected.equals(value(raw,key));}
    private static String value(String raw,String key){
        for(String line:raw.split("\\r?\\n"))if(line.startsWith(key+"="))return line.substring(key.length()+1).trim();
        return "";
    }
    private static byte[] load(InputStream in,int limit)throws IOException {
        if(in==null) throw new IOException("无法读取文件");
        try(InputStream auto=in; ByteArrayOutputStream data=new ByteArrayOutputStream()){
            byte[] b=new byte[4096]; int n;
            try {
                while((n=auto.read(b))!=-1){if(n+data.size()>limit)throw new IOException("文件太大");data.write(b,0,n);}
                return data.toByteArray();
            } finally { Arrays.fill(b,(byte)0); }
        }
    }
    @Override protected void onDestroy(){
        destroyed=true; if(running!=null)running.cancel(); worker.shutdownNow();
        if(secret!=null)secret.getText().clear(); keyUri=null; super.onDestroy();
    }

    private void main(Runnable r){runOnUiThread(()->{if(!destroyed)r.run();});}
    private void report(String s,String d){status.setText(s);detail.setText(d);}
    private void setBusy(boolean b){
        busy=b; open.setEnabled(!b); query.setEnabled(!b); probe.setEnabled(!b); keyPicker.setEnabled(!b);
        persist.setEnabled(!b);
    }
    private int dp(float value){return (int)(value*getResources().getDisplayMetrics().density+.5f);}
    private TextView label(String text,int size,int color){TextView t=new TextView(this);t.setText(text);t.setTextSize(size);t.setTextColor(color);return t;}
    private TextView heavy(String text,int size,int color){TextView t=label(text,size,color);t.setTypeface(Typeface.create("sans-serif-medium",Typeface.NORMAL));return t;}
    private void add(LinearLayout box,View child,int margin){
        LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(-1,-2);p.topMargin=dp(margin);box.addView(child,p);
    }
    private GradientDrawable shape(int background,int stroke,int round){
        GradientDrawable g=new GradientDrawable();g.setColor(background);g.setCornerRadius(dp(round));if(stroke!=0)g.setStroke(dp(1),stroke);return g;
    }
    private LinearLayout panel(String name,LinearLayout to,int margin){
        LinearLayout p=new LinearLayout(this);p.setOrientation(LinearLayout.VERTICAL);p.setPadding(dp(15),dp(13),dp(15),dp(13));
        p.setBackground(shape(0xffffffff,BORDER,17));add(to,p,margin);add(p,heavy(name,17,INK),0);return p;
    }
    private EditText field(LinearLayout box,String name,String content,int type){
        TextView label=label(name,12,SECOND); add(box,label,7);
        EditText e=new EditText(this);e.setId(View.generateViewId());label.setLabelFor(e.getId());
        e.setSaveEnabled(false);e.setSingleLine(true);e.setTextSize(15);e.setTextColor(INK);e.setInputType(type);
        e.setText(content);e.setHint(name);e.setPadding(dp(11),dp(8),dp(11),dp(8));e.setMinHeight(dp(42));
        e.setBackground(shape(0xfff7faf9,BORDER,9));add(box,e,3);return e;
    }
    private Button button(String text,boolean primary){
        Button b=new Button(this);b.setAllCaps(false);b.setText(text);b.setTextSize(14);b.setMinHeight(dp(48));
        b.setTextColor(primary?0xffffffff:TEAL);
        b.setBackground(new android.graphics.drawable.RippleDrawable(ColorStateList.valueOf(0x2558af9d),
                shape(primary?TEAL:0xfff1f7f5,primary?0:BORDER,10),null));return b;
    }
}
