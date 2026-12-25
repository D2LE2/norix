-- Sample data for the captures of the website. Every name is invented. See shoot.sh.
\set ON_ERROR_STOP on
DO $$
DECLARE o uuid; u uuid; n uuid[]; p record; w uuid; r record; i int; d uuid; b uuid; k int; t uuid; eid uuid; shop uuid; blog uuid; tools uuid;
BEGIN
SELECT id INTO o FROM organizations LIMIT 1; SELECT id INTO u FROM users LIMIT 1;
SELECT id INTO shop FROM projects WHERE name='shop'; SELECT id INTO blog FROM projects WHERE name='blog'; SELECT id INTO tools FROM projects WHERE name='internal-tools';
FOR r IN SELECT * FROM (VALUES ('fra-1','fra',8,32768,31.4,17900,'10.88.0.2'),('fra-2','fra',8,32768,46.8,12100,'10.88.0.3'),('ams-1','ams',4,16384,18.2,9800,'10.88.0.4')) v(name,zone,cpu,mem,use,free,ip) LOOP
 INSERT INTO nodes(organization_id,name,status,token_hash,last_seen_at,cpu_cores,memory_total_mb,docker_socket,hostname,agent_version,cpu_usage_percent,memory_free_mb,disk_free_mb,role,zone,wg_address,network_status,network_generation,network_observed_generation,kvm_level)
 VALUES(o,r.name,'online',sha256(r.name::bytea),now(),r.cpu,r.mem,true,r.name||'.example.com','__VERSION__',r.use,r.free,182000,'worker',r.zone,r.ip,'ready',4,4,1);
END LOOP;
SELECT array_agg(id ORDER BY name) INTO n FROM nodes WHERE zone IN('fra','ams');
FOR r IN SELECT * FROM (VALUES
 (shop,'storefront','ghcr.io/acme/storefront:2.14.0','git','https://github.com/acme/storefront','main','running',3000,3,1024,'shop.example.com',14),
 (shop,'checkout-api','ghcr.io/acme/checkout-api:1.9.3','git','https://github.com/acme/checkout-api','main','running',8080,2,512,'api.shop.example.com',22),
 (shop,'image-resizer','ghcr.io/acme/image-resizer:0.8.1','image','','','running',8000,1,512,'img.shop.example.com',5),
 (blog,'blog-web','ghcr.io/acme/blog:5.2.0','git','https://github.com/acme/blog','main','running',4321,2,256,'blog.example.com',9),
 (blog,'search','getmeili/meilisearch:v1.12','image','','','running',7700,1,1024,'',2),
 (tools,'metabase','metabase/metabase:v0.52.4','image','','','running',3000,1,2048,'bi.example.com',3),
 (tools,'status-page','louislam/uptime-kuma:1','image','','','stopped',3001,1,256,'',6)) v(pid,name,img,kind,git,ref,st,port,reps,mem,host,gen) LOOP
 INSERT INTO workloads(organization_id,project_id,environment_id,name,runtime,image_or_source,source_kind,git_url,git_ref,status,container_port,replica_count,memory_limit_mb,desired_generation,observed_generation,assigned_node_id,host_port,domain,updated_at)
 SELECT o,r.pid,e.id,r.name,'container',r.img,r.kind,r.git,r.ref,r.st,r.port,r.reps,r.mem,r.gen,r.gen,n[1+r.gen%3],20000+r.gen,r.host,now()-r.gen*interval '37 min' FROM environments e WHERE e.project_id=r.pid ORDER BY e.created_at LIMIT 1 RETURNING id INTO w;
 FOR i IN 0..r.reps-1 LOOP
  INSERT INTO workload_replicas(organization_id,workload_id,replica_index,assigned_node_id,host_port,container_port,status,desired_generation,observed_generation,container_id,ready) VALUES(o,w,i,n[1+(r.gen+i)%3],20000+r.gen*10+i,r.port,r.st,r.gen,r.gen,CASE WHEN r.st='running' THEN encode(sha256((r.name||i)::bytea),'hex') ELSE '' END,r.st='running');
 END LOOP;
 FOR k IN 0..4 LOOP
  INSERT INTO deployments(organization_id,workload_id,node_id,status,host_port,created_at,updated_at) VALUES(o,w,n[1+(r.gen+k)%3],CASE WHEN k=0 THEN r.st WHEN k=2 THEN 'failed' ELSE 'stopped' END,20000+r.gen,now()-(k*interval '19 hours'+r.gen*interval '37 min'),now()-(k*interval '19 hours'+r.gen*interval '35 min')) RETURNING id INTO d;
  IF k<>2 AND r.gen-k>0 THEN INSERT INTO workload_releases(organization_id,workload_id,deployment_id,generation,image_or_source,container_port,cpu_shares,memory_limit_mb,source,created_at) VALUES(o,w,d,r.gen-k,CASE WHEN k=0 THEN r.img ELSE split_part(r.img,':',1)||':previous-'||k END,r.port,1024,r.mem,'deploy',now()-(k*interval '19 hours'+r.gen*interval '37 min')); END IF;
 END LOOP;
 IF r.kind='git' THEN
  FOR k IN 0..2 LOOP INSERT INTO builds(organization_id,workload_id,git_url,git_ref,dockerfile_path,status,image,assigned_node_id,last_error,created_at,updated_at) VALUES(o,w,r.git,r.ref,'Dockerfile',CASE k WHEN 2 THEN 'failed' ELSE 'succeeded' END,r.img,n[1],CASE k WHEN 2 THEN 'npm run build exited with code 1' ELSE '' END,now()-(k*interval '19 hours'+r.gen*interval '38 min'),now()-(k*interval '19 hours'+r.gen*interval '36 min')) RETURNING id INTO b;
   IF k=0 THEN UPDATE workloads SET latest_build_id=b WHERE id=w; END IF;
   INSERT INTO build_logs(organization_id,build_id,line) SELECT o,b,l FROM unnest(ARRAY['cloning '||r.git||' ('||r.ref||')','found Dockerfile','#5 [deps 2/3] COPY package.json package-lock.json ./','#6 [deps 3/3] RUN npm ci','#6 11.42 added 412 packages in 11s','#9 [build 2/2] RUN npm run build','#9 18.07 build finished in 6.1s','#12 exporting to image','image ready: '||r.img]) l;
  END LOOP;
 END IF;
 IF r.host<>'' THEN INSERT INTO domain_routes(organization_id,workload_id,hostname,status,tls_mode,edge_generation) VALUES(o,w,r.host,'active','acme',12); END IF;
 INSERT INTO workload_logs(organization_id,workload_id,line,created_at) SELECT o,w,'{"level":"info","msg":"'||(ARRAY['GET /products 200','GET /cart 200','POST /orders 201','GET /healthz 200','GET /products/42 200'])[1+g%5]||'","ms":'||(4+(g*7)%38)||'}',now()-(40-g)*interval '9 sec' FROM generate_series(1,40) g;
 INSERT INTO log_segments(organization_id,project_id,workload_id,body,level,ts) SELECT o,r.pid,w,r.name||' '||(ARRAY['GET /products 200 12ms','order 48213 paid','cache miss for /products/42, refreshed','GET /healthz 200 1ms','retrying payment webhook (1/3)'])[1+g%5],CASE WHEN g%5=4 THEN 'warn' ELSE 'info' END,now()-(g*11+r.gen)*interval '1 sec' FROM generate_series(1,8) g;
 INSERT INTO workload_egress_policies(organization_id,workload_id,mode,allowlist) VALUES(o,w,CASE WHEN r.name='checkout-api' THEN 'allowlist' ELSE 'allow' END,CASE WHEN r.name='checkout-api' THEN '["api.stripe.com:443"]'::jsonb ELSE '[]' END) ON CONFLICT DO NOTHING;
 INSERT INTO network_dns_records(organization_id,project_id,workload_id,name,value,ttl_seconds) SELECT o,r.pid,w,r.name||'.'||p2.name||'.norix.internal','10.88.0.'||(2+r.gen%3),30 FROM projects p2 WHERE p2.id=r.pid ON CONFLICT DO NOTHING;
END LOOP;
INSERT INTO managed_databases(organization_id,project_id,engine,name,status,node_id,host_port,container_id,volume_path)
 SELECT o,v.p,v.e,v.name,'ready',v.n,v.port,encode(sha256(v.name::bytea),'hex'),'' FROM (VALUES (shop,'postgres','shop_db',n[2],20101),(shop,'redis','sessions',n[2],20102),(blog,'mysql','blog_db',n[3],20103)) v(p,e,name,n,port);
UPDATE managed_databases m SET volume_path=h.host||'-data', connection_uri=CASE engine WHEN 'postgres' THEN 'postgres://norix:******@'||h.host||':5432/'||m.name||'?sslmode=disable' WHEN 'mysql' THEN 'mysql://norix:******@'||h.host||':3306/'||m.name ELSE 'redis://default:******@'||h.host||':6379/0' END
 FROM (SELECT id,'norix-mdb-'||left(replace(id::text,'-',''),12) AS host FROM managed_databases) h WHERE h.id=m.id;
FOR k IN 0..3 LOOP INSERT INTO managed_database_operations(organization_id,database_id,kind,status,node_id,file,size_bytes,created_at,sent_at,finished_at)
 SELECT o,id,'backup','done',node_id,name||'-'||k||'.dump',18400000-k*210000,now()-k*interval '26 hours',now()-k*interval '26 hours',now()-k*interval '26 hours' FROM managed_databases WHERE name='shop_db'; END LOOP;
UPDATE managed_databases SET last_backup_at=now()-CASE name WHEN 'shop_db' THEN interval '20 min' WHEN 'sessions' THEN interval '5 hours' ELSE interval '1 day' END;
FOR i IN 1..2 LOOP INSERT INTO pr_previews(organization_id,project_id,repo,pr_number,status,preview_url,ttl_seconds,expires_at) VALUES(o,shop,'acme/storefront',180+i*4,CASE i WHEN 1 THEN 'ready' ELSE 'building' END,CASE i WHEN 1 THEN 'https://pr-184.preview.example.com' ELSE '' END,86400,now()+interval '20 hours'); END LOOP;
INSERT INTO sandboxes(organization_id,project_id,name,template,status,ttl_seconds,cpu,memory_mb,egress_mode,expires_at) VALUES(o,tools,'agent-run-51','python','ready',3600,1,512,'restricted',now()+interval '3 hours'),(o,tools,'data-check','node','ready',7200,2,1024,'deny',now()+interval '5 hours');
INSERT INTO wasm_functions(organization_id,project_id,name,image_ref,status,fuel_limit,memory_limit_mb,listen_port,hostname) VALUES(o,shop,'geo-redirect','ghcr.io/acme/geo-redirect:1.0.2','ready',1000000,64,18301,'geo.example.com');
INSERT INTO backups(organization_id,filename,size_bytes,status,message,created_by,created_at) SELECT o,'norix-'||to_char(now()-g*interval '1 day','YYYYMMDD')||'T030000Z.dump',48200000-g*310000,'completed','','schedule',date_trunc('day',now())-g*interval '1 day'+interval '3 hours' FROM generate_series(0,5) g;
INSERT INTO alert_rules(organization_id,name,kind,threshold,channel) VALUES(o,'CPU above 85%','cpu',85,'log') RETURNING id INTO eid;
INSERT INTO alert_events(organization_id,rule_id,message,status,created_at) VALUES(o,eid,'fra-2 CPU at 88% for 5 minutes','resolved',now()-interval '6 hours');
INSERT INTO teams(organization_id,name,slug) VALUES(o,'Storefront','storefront') RETURNING id INTO t;
INSERT INTO team_quotas(organization_id,team_id,max_cpu,max_memory_mb,max_disk_gb,max_sandboxes,max_previews,max_workloads,max_replicas) VALUES(o,t,16,32768,200,5,10,20,40) ON CONFLICT DO NOTHING;
INSERT INTO users(organization_id,email,email_normalized,name,role,password_hash) VALUES(o,'sam@example.com','sam@example.com','Sam Okafor','member','x'),(o,'noor@example.com','noor@example.com','Noor Haddad','admin','x');
INSERT INTO team_members(organization_id,team_id,user_id,role) SELECT o,t,id,'member' FROM users;
UPDATE projects SET team_id=t WHERE id=shop;
INSERT INTO metric_samples(organization_id,node_id,name,labels,value,ts) SELECT o,x.id,m,'{}',CASE m WHEN 'node_cpu_usage_percent' THEN 30+14*sin(g/7.0+length(x.name)+x.cpu_cores)+((g*37)%9) ELSE x.memory_free_mb-600*sin(g/11.0) END,now()-(120-g)*interval '30 sec' FROM nodes x, generate_series(1,120) g, unnest(ARRAY['node_cpu_usage_percent','node_memory_free_mb']) m WHERE x.id=ANY(n);
INSERT INTO audit_events(organization_id,actor_user_id,actor_email,action,resource_type,resource_id,created_at) SELECT o,u,'alex@example.com',a,'workload','storefront',now()-g*interval '3 hours' FROM unnest(ARRAY['workload.deploy','domain.create','workload.update','node.drain','workload.rollback']) WITH ORDINALITY q(a,g);
END $$;
-- The machine of the control plane also looks like a server.
CREATE FUNCTION demo_local() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.is_local THEN NEW.cpu_usage_percent=12; NEW.memory_total_mb=8192; NEW.memory_free_mb=5100; NEW.cpu_cores=4; NEW.disk_free_mb=96000; NEW.name='fra-0'; NEW.hostname='fra-0.example.com'; NEW.zone='fra'; NEW.network_status='ready'; NEW.wg_address='10.88.0.1'; END IF; RETURN NEW; END $$;
CREATE TRIGGER demo_local BEFORE INSERT OR UPDATE ON nodes FOR EACH ROW EXECUTE FUNCTION demo_local();
UPDATE workload_releases SET image_or_source=split_part(image_or_source,':',1)||':'||CASE right(image_or_source,1) WHEN '1' THEN '2.13.4' WHEN '3' THEN '2.13.1' ELSE '2.12.0' END WHERE image_or_source LIKE '%previous-%';
UPDATE sandboxes SET project_id=(SELECT id FROM projects WHERE name='shop');
