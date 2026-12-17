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
    private Spinner openProtocol;
    private int querySshPort;
    private String queryRouter, queryUser;
    private Uri queryKey;
    private Uri keyUri;
    private RouterSsh running;
    private volatile boolean destroyed;
    private boolean busy;
    private LinearLayout form;
    private ScrollView home;
    private LinearLayout results;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        ScrollView scroll=new ScrollView(this); home=scroll; scroll.setFillViewport(true); scroll.setBackgroundColor(0xfff1f6f5);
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
        GradientDrawable heroBg=new GradientDrawable(GradientDrawable.Orientation.TL_BR,new int[]{0xff122e35,0xff175b59});
        heroBg.setCornerRadius(dp(24)); hero.setBackground(heroBg); hero.setPadding(dp(19),dp(17),dp(19),dp(19));
        add(form,hero,0);
        TextView brand=label("ASUS ROUTER  /  SSH",12,0xfface6da); brand.setLetterSpacing(.08f); add(hero,brand,0);
        add(hero,heavy("路由端口助手",27,0xffffffff),6);
        add(hero,label("查状态，或一键放行路由器自身的 TCP / UDP 端口。",14,0xffd5eee8),6);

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
        targetPort=field(action,"目标端口","28000",InputType.TYPE_CLASS_NUMBER);
        add(action,label("开放协议",12,SECOND),8);
        openProtocol=protocolPicker(false); add(action,openProtocol,2);
        persist=new Switch(this); persist.setText("写入持久规则"); persist.setTextColor(INK); persist.setChecked(false);
        persist.setSaveEnabled(false);
        add(action,persist,7);
        add(action,label("默认临时放行；持久模式需路由器启用 JFFS 自定义脚本。不是局域网设备的端口转发。",12,SECOND),5);
        open=button("连接并开放端口",true); add(action,open,10);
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
            command=Endpoint.command(operation,servicePort,persist.isChecked(), openProtocol.getSelectedItemPosition()==0?"tcp":"udp");
            if(keyUri==null && secret.length()==0) throw new IllegalArgumentException("请输入 SSH 密码，或选择私钥文件");
        }catch(IllegalArgumentException e){report("请检查输入",e.getMessage());return;}
        final boolean permanent=persist.isChecked();
        if("open".equals(operation) && permanent) {
            new AlertDialog.Builder(this).setTitle("写入持久开放规则？")
                .setMessage("将开放 "+openProtocol.getSelectedItem()+" "+servicePort+"，并写入启动脚本；路由器重启后仍可能保持开放。")
                .setNegativeButton("取消",null).setPositiveButton("确定开放",(d,w)->start(router,port,username,operation,command,servicePort)).show();
        } else start(router,port,username,operation,command,servicePort);
    }

    private void start(String router,int port,String username,String operation,String command,int servicePort){
        if(busy || destroyed)return;
        final Uri selected="close".equals(operation)?queryKey:keyUri;
        final char[] chars=new char[secret.length()];
        secret.getText().getChars(0,chars.length,chars,0);
        ByteBuffer encoded=StandardCharsets.UTF_8.encode(CharBuffer.wrap(chars));
        final byte[] password=new byte[encoded.remaining()]; encoded.get(password);
        if(encoded.hasArray()) Arrays.fill(encoded.array(),(byte)0);
        Arrays.fill(chars,'\0'); secret.getText().clear();
        if("query".equals(operation)){querySshPort=port; queryRouter=router; queryUser=username; queryKey=selected;}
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
                main(()->{running=null; setBusy(false); render(operation,servicePort,result.status,raw);});
            }catch(Exception e) {
                String cause=e.getMessage()==null?e.getClass().getSimpleName():e.getMessage();
                if(cause.toLowerCase(java.util.Locale.ROOT).contains("hostkey has been changed"))
                    cause="主机密钥已改变，连接已拒绝。请在路由器侧核实，不能在这里覆盖原记录。";
                final String safe=cause;
                main(()->{report("操作未确认成功",safe); if("query".equals(operation)||"close".equals(operation)) showRules(null,safe);});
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
        if(code!=0){String msg=raw.isEmpty()?"没有返回详细信息。":raw.substring(0,Math.min(raw.length(),8000)); report("路由器返回错误 · "+code,msg); if("query".equals(operation)||"close".equals(operation)) showRules(null,"路由器返回错误 · "+code+"\n"+msg); return;}
        if("probe".equals(operation)){
            boolean ok=match(raw,"CONNECTED","1");
            report(ok?"SSH 已连接":"SSH 返回未确认",raw);
            return;
        }
        if("query".equals(operation)||"close".equals(operation)) {
            String normalized=raw.replace("\r\n","\n");
            String start="QUERY_ALL=1\n", end="\nQUERY_ALL_END=1";
            int from=normalized.indexOf(start);
            int to=from<0?-1:normalized.indexOf(end,from+start.length());
            if(to<from+start.length() || from<0) {report("未收到完整的端口列表","请重试查询。"); showRules(null,"未收到完整的端口列表。"+(raw.isEmpty()?"":"\n"+raw)); return;}
            report("查询完成","已在独立页面显示入站放行规则。");
            showRules(normalized.substring(from+start.length(),to),null);
            if("close".equals(operation)){
                int removed=0, unavailable=0;
                StringBuilder notes=new StringBuilder();
                for(String line:normalized.substring(0,from).split("\\n")){
                    if(line.startsWith("CLOSED=")) removed++;
                    if(line.startsWith("UNAVAILABLE=")){ unavailable++; notes.append(explainUnavailable(line.substring(12))).append('\n'); }
                }
                String summary=match(normalized,"CLOSE_DONE","1") ? "已移除 "+removed+" 项，无法移除 "+unavailable+" 项。"
                    : "没有收到操作完成确认，请检查刷新后的规则。";
                new AlertDialog.Builder(this).setTitle("关闭结果").setMessage(summary+"\n仅移除本工具规则，不保证端口已被阻断。"+(notes.length()==0?"":"\n\n"+notes)).setPositiveButton("知道了",null).show();
            }
            return;
        }
        String live=value(raw,"LIVE");
        String persisted=value(raw,"PERSISTENT");
        boolean consistent=Integer.toString(p).equals(value(raw,"PORT")) && value(raw,"PROTOCOL").equals(openProtocol.getSelectedItemPosition()==0?"tcp":"udp");
        if(!consistent || (!"1".equals(live)&&!"0".equals(live))){
            report("返回结果无法确认",raw); return;
        }
        String pstate="1".equals(persisted)?"已写入启动规则":"0".equals(persisted)?"没有持久规则":"disabled".equals(persisted)?"持久功能不可用":"未知";
        report(("1".equals(live)?"已开放":"未开放")+" · "+openProtocol.getSelectedItem()+" "+p,"当前："+("1".equals(live)?"已放行":"未放行")+"\n持久："+pstate+(raw.isEmpty()?"":"\n\n"+raw));
    }
    private void showRules(String data,String error) {
        android.view.inputmethod.InputMethodManager ime=(android.view.inputmethod.InputMethodManager)getSystemService(INPUT_METHOD_SERVICE);
        if(ime!=null) ime.hideSoftInputFromWindow(home.getWindowToken(),0);
        results=new LinearLayout(this); results.setOrientation(LinearLayout.VERTICAL);
        results.setBackgroundColor(0xfff1f6f5); results.setPadding(dp(16),dp(12),dp(16),dp(10));
        if(Build.VERSION.SDK_INT>=35) results.setOnApplyWindowInsetsListener((v,insets)->{
            android.graphics.Insets b=insets.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout()|WindowInsets.Type.ime());
            v.setPadding(b.left+dp(16),b.top+dp(12),b.right+dp(16),b.bottom+dp(10));
            return insets;
        });
        LinearLayout bar=new LinearLayout(this); bar.setGravity(Gravity.CENTER_VERTICAL);
        Button back=button("‹ 返回",false); back.setOnClickListener(v->leaveResults()); bar.addView(back);
        TextView title=heavy("入站放行规则",20,INK); title.setGravity(Gravity.CENTER);
        bar.addView(title,new LinearLayout.LayoutParams(0,dp(48),1));
        Button copy=button("复制",false); bar.addView(copy);
        String content=error==null?data:error;
        copy.setOnClickListener(v->{
            android.content.ClipboardManager clipboard=(android.content.ClipboardManager)getSystemService(CLIPBOARD_SERVICE);
            if(content.length()>200000){Toast.makeText(this,"结果太长，不能一次复制。可在单条规则详情中查看。",Toast.LENGTH_LONG).show();return;}
            if(clipboard!=null) clipboard.setPrimaryClip(ClipData.newPlainText("入站放行规则",content));
            if(Build.VERSION.SDK_INT<33) Toast.makeText(this,"已复制",Toast.LENGTH_SHORT).show();
        });
        add(results,bar,0);
        results.setFocusableInTouchMode(true);
        if(error!=null){
            add(results,heavy("查询未完成",16,INK),14);
            ScrollView message=new ScrollView(this);
            TextView explanation=label(error,14,SECOND); explanation.setTextIsSelectable(true);
            message.addView(explanation); results.addView(message,new LinearLayout.LayoutParams(-1,0,1));
        } else {
            String policy="未知";
            java.util.ArrayList<String[]> all=new java.util.ArrayList<>();
            for(String line:data.split("\\n")){
                if(line.startsWith("INPUT 默认策略: ")) policy=line.substring("INPUT 默认策略: ".length());
                else if(line.startsWith("TCP ")||line.startsWith("UDP ")) all.add(new String[]{line,""});
                else if(line.startsWith("  -A ")&&!all.isEmpty()) all.get(all.size()-1)[1]=line.trim();
            }
            add(results,label("IPv4 INPUT · 默认策略 "+policy+" · 不代表公网可达",12,SECOND),10);
            EditText search=field(results,"筛选规则","",InputType.TYPE_CLASS_TEXT);
            search.setHint("端口、链或来源");
            Spinner protoFilter=protocolPicker(true); add(results,protoFilter,3);
            java.util.LinkedHashSet<String> selected=new java.util.LinkedHashSet<>();
            Button selectAll=button("全选可关闭",false), close=button("关闭所选 (0)",true);
            LinearLayout operations=new LinearLayout(this); add(results,operations,4);
            operations.addView(selectAll,new LinearLayout.LayoutParams(0,dp(48),1));
            operations.addView(close,new LinearLayout.LayoutParams(0,dp(48),1)); close.setEnabled(false);
            Runnable selection=()->{close.setText("关闭所选 ("+selected.size()+")"); close.setEnabled(!selected.isEmpty()&&!busy);};
            search.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_DONE);
            TextView count=label("",12,SECOND); add(results,count,8);
            FrameLayout body=new FrameLayout(this);
            LinearLayout.LayoutParams bodyParams=new LinearLayout.LayoutParams(-1,0,1); bodyParams.topMargin=dp(6);
            results.addView(body,bodyParams);
            ListView list=new ListView(this); list.setFastScrollEnabled(true); list.setDividerHeight(dp(5));
            list.setDivider(new android.graphics.drawable.ColorDrawable(0xfff1f6f5)); list.setDividerHeight(dp(5));
            TextView empty=label("",15,SECOND); empty.setGravity(Gravity.CENTER);
            body.addView(list,new FrameLayout.LayoutParams(-1,-1)); body.addView(empty,new FrameLayout.LayoutParams(-1,-1));
            list.setEmptyView(empty);
            final java.util.ArrayList<String[]> visible=new java.util.ArrayList<>();
            BaseAdapter adapter=new BaseAdapter(){
                public int getCount(){return visible.size();}
                public Object getItem(int pos){return visible.get(pos);}
                public long getItemId(int pos){return pos;}
                public View getView(int pos,View recycled,android.view.ViewGroup parent){
                    LinearLayout row=(LinearLayout)recycled;
                    if(row==null){
                        row=new LinearLayout(MainActivity.this); row.setOrientation(LinearLayout.VERTICAL);
                        row.setPadding(dp(12),dp(8),dp(16),dp(8));
                        row.setBackground(shape(0xffffffff,BORDER,10));
                        CheckBox check=new CheckBox(MainActivity.this); check.setTextColor(TEAL);
                        check.setMinHeight(dp(32)); add(row,check,0); TextView raw=label("",12,SECOND);
                        raw.setMaxLines(2); raw.setEllipsize(android.text.TextUtils.TruncateAt.END); add(row,raw,1);
                    }
                    String[] item=visible.get(pos);
                    CheckBox check=(CheckBox)row.getChildAt(0);
                    String id=managedRule(item,querySshPort);
                    check.setText(item[0]+(id==null?" · 不可关闭":""));
                    check.setOnCheckedChangeListener(null);
                    check.setChecked(id!=null&&selected.contains(id));
                    check.setOnClickListener(v->{
                        if(id==null){check.setChecked(false); Toast.makeText(MainActivity.this,"只可关闭本工具创建的独立端口规则，SSH 端口不允许关闭。",Toast.LENGTH_SHORT).show(); return;}
                        if(check.isChecked()){
                            if(selected.size()>=128){check.setChecked(false); Toast.makeText(MainActivity.this,"每次最多选择 128 项",Toast.LENGTH_SHORT).show();return;}
                            selected.add(id);
                        }else selected.remove(id);
                        selection.run(); notifyDataSetChanged();
                    });
                    row.setOnClickListener(v->new AlertDialog.Builder(MainActivity.this).setTitle(item[0]).setMessage(item[1]).setPositiveButton("关闭",null).show());
                    ((TextView)row.getChildAt(1)).setText(item[1]);
                    return row;
                }
            };
            list.setAdapter(adapter);
            list.setOnItemClickListener((parent,view,pos,id)->{
                String[] item=visible.get(pos);
                new AlertDialog.Builder(this).setTitle(item[0]).setMessage(item[1]).setPositiveButton("关闭",null).show();
            });
            Runnable filter=()->{
                String q=search.getText().toString().trim().toLowerCase(java.util.Locale.ROOT);
                visible.clear();
                int mode=protoFilter.getSelectedItemPosition();
                for(String[] item:all) if((mode==0||item[0].startsWith(mode==1?"TCP ":"UDP "))&&matchesRule(item,q))visible.add(item);
                java.util.HashSet<String> visibleIds=new java.util.HashSet<>();
                for(String[] item:visible){String rule=managedRule(item,querySshPort); if(rule!=null)visibleIds.add(rule);}
                selected.retainAll(visibleIds); selection.run();
                count.setText(visible.size()+" / "+all.size()+" 条规则 · 点按查看原文");
                empty.setText(all.isEmpty()?"未发现明确指定目标端口的放行规则":"没有匹配的规则");
                adapter.notifyDataSetChanged(); if(!visible.isEmpty()) list.setSelection(0);
            };
            search.addTextChangedListener(new android.text.TextWatcher(){
                public void beforeTextChanged(CharSequence s,int a,int c,int f){}
                public void onTextChanged(CharSequence s,int a,int b,int c){filter.run();}
                public void afterTextChanged(android.text.Editable e){}
            });
            protoFilter.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener(){
                public void onItemSelected(AdapterView<?> parent,View v,int pos,long id){filter.run();}
                public void onNothingSelected(AdapterView<?> parent){}
            });
            selectAll.setOnClickListener(v->{
                java.util.LinkedHashSet<String> possible=new java.util.LinkedHashSet<>();
                for(String[] item:visible){String rule=managedRule(item,querySshPort); if(rule!=null)possible.add(rule);}
                if(selected.size()==Math.min(128,possible.size())){selected.clear();}
                else for(String[] item:visible){String rule=managedRule(item,querySshPort); if(rule!=null)selected.add(rule); if(selected.size()>=128)break;}
                selection.run(); adapter.notifyDataSetChanged();
                if(selected.size()==128) Toast.makeText(this,"已选择最多 128 项",Toast.LENGTH_SHORT).show();
            });
            close.setOnClickListener(v->confirmClose(selected));
            filter.run();
        }
        setContentView(results); results.requestFocus();
    }

    private static String explainUnavailable(String outcome){
        int at=outcome.indexOf(' ');
        if(at<0)return outcome;
        String rule=outcome.substring(0,at).toUpperCase(java.util.Locale.ROOT), reason=outcome.substring(at+1);
        switch(reason){
            case "ssh-protected": reason="SSH 端口受保护"; break;
            case "not-app-managed": reason="不是本工具创建的规则，或规则已不存在"; break;
            case "boot-hook-unreadable": reason="无法读取路由器的启动脚本"; break;
            case "delete-failed": reason="路由器未能删除规则"; break;
            case "cannot-confirm-removal": reason="无法确认规则已移除"; break;
        }
        return rule+" · "+reason;
    }

    private Spinner protocolPicker(boolean all){
        Spinner spinner=new Spinner(this);
        ArrayAdapter<String> labels=new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,
            all?new String[]{"全部协议","TCP","UDP"}:new String[]{"TCP","UDP"});
        labels.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        spinner.setAdapter(labels); spinner.setMinimumHeight(dp(40));
        return spinner;
    }

    private static final java.util.regex.Pattern RULE_TOKEN=java.util.regex.Pattern.compile("\"(?:[^\"\\\\]|\\\\.)*\"|[^\\s\"]+");
    private static boolean isManagedComment(String raw){
        java.util.regex.Matcher token=RULE_TOKEN.matcher(raw);
        while(token.find()) if("--comment".equals(token.group())&&token.find()){
            String value=token.group();
            return "ASUS-Port-Opener-managed".equals(value)||"\"ASUS-Port-Opener-managed\"".equals(value);
        }
        return false;
    }

    private static String managedRule(String[] item,int sshPort){
        if(!isManagedComment(item[1]))return null;
        String header=item[0];
        int end=header.indexOf(' ',4);
        String number=header.substring(4,end<0?header.length():end);
        if(!number.matches("[0-9]{1,5}"))return null;
        int port=Integer.parseInt(number);
        return port<1||port>65535||(header.startsWith("TCP ")&&(port==sshPort||port==22))?null:header.substring(0,3).toLowerCase(java.util.Locale.ROOT)+":"+port;
    }

    private void confirmClose(java.util.Collection<String> selected){
        if(busy||selected.isEmpty()||queryRouter==null||queryUser==null)return;
        String command=Endpoint.close(selected);
        String router=queryRouter;
        String username=queryUser;
        int ssh=querySshPort;
        EditText auth=new EditText(this);
        auth.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_PASSWORD);
        auth.setSaveEnabled(false); auth.setHint(queryKey==null?"SSH 密码":"私钥口令（可留空）");
        AlertDialog d=new AlertDialog.Builder(this).setTitle("关闭 "+selected.size()+" 项规则？")
            .setMessage("路由器："+router+":"+ssh+"\n仅移除本工具添加的规则；其他防火墙规则和默认策略不变。")
            .setView(auth).setNegativeButton("取消",null).setPositiveButton("确认移除",null).create();
        d.setOnDismissListener(x->auth.getText().clear()); d.show();
        d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v->{
            if(busy)return;
            if(queryKey==null&&auth.length()==0){auth.setError("请输入 SSH 密码");return;}
            secret.setText(auth.getText());
            start(router,ssh,username,"close",command,0);
            d.dismiss();
        });
    }

    private static boolean matchesRule(String[] item,String query){
        if(query.isEmpty()) return true;
        if(query.matches("[0-9]{1,5}")){
            int port=Integer.parseInt(query);
            if(port<1||port>65535) return false;
            int end=item[0].indexOf(' ',4);
            String ports=item[0].substring(4,end<0?item[0].length():end);
            for(String part:ports.split(",")){
                String[] ends=part.split("-",2);
                try{
                    int low=Integer.parseInt(ends[0]);
                    int high=ends.length==2?Integer.parseInt(ends[1]):low;
                    if(low<=port&&port<=high) return true;
                }catch(NumberFormatException ignored){}
            }
            return false;
        }
        return (item[0]+" "+item[1]).toLowerCase(java.util.Locale.ROOT).contains(query);
    }

    private void leaveResults(){
        if(results==null)return;
        android.view.inputmethod.InputMethodManager ime=(android.view.inputmethod.InputMethodManager)getSystemService(INPUT_METHOD_SERVICE);
        if(ime!=null) ime.hideSoftInputFromWindow(results.getWindowToken(),0);
        results=null; setContentView(home);
    }
    @Override public void onBackPressed(){if(results!=null)leaveResults();else super.onBackPressed();}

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
        persist.setEnabled(!b); openProtocol.setEnabled(!b);
        host.setEnabled(!b); sshPort.setEnabled(!b); user.setEnabled(!b); secret.setEnabled(!b); targetPort.setEnabled(!b);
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
