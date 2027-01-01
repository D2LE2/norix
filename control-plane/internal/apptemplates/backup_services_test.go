package apptemplates

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

func escape(text string) string { return url.QueryEscape(text) }

func one(place, data string) map[string]string { return map[string]string{place: data} }

// bearer leaves the key of the service in each request.
func (s *liveService) bearer(token string) {
	s.Helper()
	if token == "" {
		s.Fatal("it gave no key")
	}
	s.headers["Authorization"] = "Bearer " + token
}

func (s *liveService) basic(user, password string) {
	s.headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

// field is a hidden value of a page, such as the one that every form has to send back.
func (s *liveService) field(path, pattern string) string {
	s.Helper()
	return match(s.T, pattern, s.ask("GET", path, nil))
}

const someone = "ana@example.com"

var backupServices = map[string]backupService{
	"actual-budget": {
		setup: func(s *liveService) {
			s.ask("POST", "/account/bootstrap", object2("password", servicePassword))
		},
		login: func(s *liveService) {
			s.headers["X-Actual-Token"] = text(s.json("POST", "/account/login", object2("password", servicePassword)), "data", "token")
		},
		save: func(s *liveService, value string) {
			var budget bytes.Buffer
			files := zip.NewWriter(&budget)
			file, _ := files.Create("metadata.json")
			_, _ = io.WriteString(file, value)
			_ = files.Close()
			s.headers["X-Actual-File-Id"], s.headers["X-Actual-Name"], s.headers["X-Actual-Format"] = value, value, "2"
			s.headers["Content-Type"] = "application/encrypted-file"
			s.ask("POST", "/sync/upload-user-file", budget.Bytes())
			delete(s.headers, "Content-Type")
		},
		read: func(s *liveService) map[string]string {
			all := s.json("GET", "/sync/list-user-files", nil)
			found := ""
			for _, file := range list(all, "data") {
				s.headers["X-Actual-File-Id"] = text(file, "fileId")
				found += text(file, "name") + " " + fmt.Sprint(len(s.ask("GET", "/sync/download-user-file", nil)) > 50) + "\n"
			}
			return one("data", found)
		},
	},
	"changedetection": {
		login: func(s *liveService) {
			s.headers["X-Api-Key"] = match(s.T, `"api_access_token": ?"([^"]+)"`, s.in("sh", "-c", "cat /datastore/*.json"))
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/v1/watch", map[string]any{"url": "http://example.com/" + value, "title": value, "paused": true})
			time.Sleep(5 * time.Second) // It writes its file a moment later.
		},
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/v1/watch", nil)) },
	},
	"directus": {
		ready: "/server/ping",
		login: func(s *liveService) {
			s.bearer(text(s.json("POST", "/auth/login", map[string]any{"email": "admin@example.com", "password": servicePassword}), "data", "access_token"))
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/files", upload{field: "file", name: value + ".txt", content: "inside " + value, more: form{"title": value}})
		},
		read: func(s *liveService) map[string]string {
			all := s.json("GET", "/files", nil)
			titles, files := "", ""
			for _, file := range list(all, "data") {
				titles += text(file, "title") + "\n"
				files += s.ask("GET", "/assets/"+text(file, "id"), nil) + "\n"
			}
			return map[string]string{"database": titles, "files": files}
		},
	},
	"flowise": {
		ready: "/api/v1/ping",
		setup: func(s *liveService) {
			s.ask("POST", "/api/v1/account/register", map[string]any{"user": map[string]any{"name": "Ana", "email": someone, "type": "personal", "credential": servicePassword}})
		},
		login: func(s *liveService) {
			s.headers["X-Request-From"] = "internal"
			s.ask("POST", "/api/v1/auth/login", map[string]any{"email": someone, "password": servicePassword})
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/v1/chatflows", map[string]any{"name": value, "flowData": `{"nodes":[],"edges":[]}`, "type": "CHATFLOW"})
			s.file("/home/node/.flowise/uploads.txt", value) // It only writes here for the nodes that keep files.
		},
		read: func(s *liveService) map[string]string {
			return map[string]string{"database": s.ask("GET", "/api/v1/chatflows", nil), "files": s.in("cat", "/home/node/.flowise/uploads.txt")}
		},
	},
	"freshrss": {
		setup: func(s *liveService) {
			s.in("./cli/do-install.php", "--default-user", "ana", "--db-type", "sqlite", "--auth-type", "form")
			s.in("./cli/create-user.php", "--user", "ana", "--password", servicePassword, "--no-default-feeds")
			s.in("sh", "-c", "chown -R apache:www-data /var/www/FreshRSS/data 2>/dev/null || chown -R www-data:www-data /var/www/FreshRSS/data")
		},
		save: func(s *liveService, value string) {
			s.in("sh", "-c", `printf '<opml version="2.0"><body><outline text="%s"><outline type="rss" text="%s" xmlUrl="http://127.0.0.1/%s.xml"/></outline></body></opml>' "$0" "$0" "$0" >/tmp/feeds.opml; ./cli/import-for-user.php --user ana --filename /tmp/feeds.opml`, value)
			s.file("/var/www/FreshRSS/extensions/mine.txt", value)
		},
		read: func(s *liveService) map[string]string {
			return map[string]string{"data": s.in("./cli/export-opml-for-user.php", "--user", "ana"), "extensions": s.in("cat", "/var/www/FreshRSS/extensions/mine.txt")}
		},
	},
	"ghost": {
		setup: func(s *liveService) {
			s.headers["Origin"] = "http://localhost:2368"
			s.ask("POST", "/ghost/api/admin/authentication/setup/", map[string]any{"setup": []any{map[string]any{"name": "Ana", "email": someone, "password": servicePassword, "blogTitle": "Test"}}})
		},
		login: func(s *liveService) {
			s.headers["Origin"] = "http://localhost:2368"
			s.ask("POST", "/ghost/api/admin/session/", map[string]any{"username": someone, "password": servicePassword})
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/ghost/api/admin/posts/", map[string]any{"posts": []any{map[string]any{"title": value, "status": "published"}}})
			s.ask("POST", "/ghost/api/admin/files/upload/", upload{field: "file", name: value + ".txt", content: "inside " + value})
		},
		read: func(s *liveService) map[string]string {
			return map[string]string{"database": s.ask("GET", "/ghost/api/admin/posts/?fields=title", nil), "files": s.in("sh", "-c", "cat $(find /var/lib/ghost/content/files -type f)")}
		},
	},
	"gitea": {
		setup: func(s *liveService) {
			// It starts again when it is installed, sometimes before it answers.
			_, _ = s.send("POST", "/", form{"db_type": "sqlite3", "db_path": "/data/gitea/gitea.db", "app_name": "Test", "app_data_path": "/data/gitea", "run_user": "git", "ssh_port": "22", "http_port": "3000",
				"app_url": "http://localhost:3000/", "admin_name": "ana", "admin_passwd": servicePassword, "admin_confirm_passwd": servicePassword, "admin_email": someone})
			s.until("the installation ends", func() bool {
				s.basic("ana", servicePassword)
				out, err := s.send("GET", "/api/v1/user", nil)
				return err == nil && out.status == 200
			})
		},
		login: func(s *liveService) { s.basic("ana", servicePassword) },
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/v1/user/repos", map[string]any{"name": value, "auto_init": true})
			s.ask("POST", "/api/v1/repos/ana/"+value+"/contents/file.txt", map[string]any{"content": base64.StdEncoding.EncodeToString([]byte("inside " + value))})
		},
		read: func(s *liveService) map[string]string {
			var repos []map[string]any
			_ = json.Unmarshal([]byte(s.ask("GET", "/api/v1/user/repos", nil)), &repos)
			names, files := "", ""
			for _, repo := range repos {
				names += text(repo, "name") + "\n"
				files += s.ask("GET", "/ana/"+text(repo, "name")+"/raw/branch/main/file.txt", nil) + "\n"
			}
			return map[string]string{"data, its database": names, "data, its repositories": files}
		},
	},
	"grafana": {
		login: func(s *liveService) { s.basic("admin", servicePassword) },
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/folders", object2("title", value))
		},
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/folders", nil)) },
	},
	"jellyfin": {
		ready: "/Users/Public",
		setup: func(s *liveService) {
			s.ask("POST", "/Startup/Configuration", map[string]any{"UICulture": "en-US", "MetadataCountryCode": "US", "PreferredMetadataLanguage": "en"})
			s.ask("GET", "/Startup/User", nil)
			s.ask("POST", "/Startup/User", map[string]any{"Name": "ana", "Password": servicePassword})
			s.ask("POST", "/Startup/Complete", nil)
		},
		login: func(s *liveService) {
			s.headers["Authorization"] = `MediaBrowser Client="test", Device="test", DeviceId="test", Version="1"`
			token := text(s.json("POST", "/Users/AuthenticateByName", map[string]any{"Username": "ana", "Pw": servicePassword}), "AccessToken")
			s.headers["Authorization"] += `, Token="` + token + `"`
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/Users/New", map[string]any{"Name": value, "Password": servicePassword})
			s.file("/media/film.txt", value)
			s.file("/cache/mine.txt", value)
		},
		read: func(s *liveService) map[string]string {
			return map[string]string{"config": s.ask("GET", "/Users", nil), "media": s.in("cat", "/media/film.txt"), "cache": s.in("cat", "/cache/mine.txt")}
		},
	},
	"linkding": {
		login: func(s *liveService) {
			s.ask("POST", "/login/", form{"username": "admin", "password": servicePassword, "csrfmiddlewaretoken": s.field("/login/", `name="csrfmiddlewaretoken" value="([^"]+)"`)})
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/bookmarks/new", form{"url": "http://127.0.0.1/" + value, "title": value, "tag_string": "", "description": "", "notes": "", "csrfmiddlewaretoken": s.field("/bookmarks/new", `name="csrfmiddlewaretoken" value="([^"]+)"`)})
		},
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/bookmarks", nil)) },
	},
	"mealie": {
		login: func(s *liveService) {
			s.bearer(text(s.json("POST", "/api/auth/token", form{"username": "changeme@example.com", "password": "MyPassword"}), "access_token"))
		},
		save: func(s *liveService, value string) { s.ask("POST", "/api/recipes", object2("name", value)) },
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/recipes", nil)) },
	},
	"meilisearch": {
		login: func(s *liveService) { s.bearer(s.env["MEILI_MASTER_KEY"]) },
		save: func(s *liveService, value string) {
			task := text(s.json("POST", "/indexes/notes/documents?primaryKey=id", []any{map[string]any{"id": value, "text": value}}), "taskUid")
			s.until("the document is in the index", func() bool { return text(s.json("GET", "/tasks/"+task, nil), "status") == "succeeded" })
		},
		read: func(s *liveService) map[string]string {
			return one("data", s.ask("GET", "/indexes/notes/documents", nil))
		},
	},
	"memos": {
		setup: func(s *liveService) {
			s.ask("POST", "/api/users", map[string]any{"username": "ana", "password": servicePassword, "role": "ADMIN"})
		},
		login: func(s *liveService) {
			s.bearer(text(s.json("POST", "/api/auth/signin", map[string]any{"passwordCredentials": map[string]any{"username": "ana", "password": servicePassword}}), "accessToken"))
		},
		save: func(s *liveService, value string) { s.ask("POST", "/api/memos", object2("content", value)) },
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/memos", nil)) },
	},
	"metabase": {
		ready: "/api/health",
		setup: func(s *liveService) {
			s.ask("POST", "/api/setup", map[string]any{"token": text(s.json("GET", "/api/session/properties", nil), "setup-token"), "user": map[string]any{"first_name": "Ana", "last_name": "Test", "email": someone, "password": servicePassword, "site_name": "Test"}, "prefs": map[string]any{"site_name": "Test", "allow_tracking": false}})
		},
		login: func(s *liveService) {
			s.headers["X-Metabase-Session"] = text(s.json("POST", "/api/session", map[string]any{"username": someone, "password": servicePassword}), "id")
		},
		save: func(s *liveService, value string) { s.ask("POST", "/api/collection", object2("name", value)) },
		read: func(s *liveService) map[string]string { return one("database", s.ask("GET", "/api/collection", nil)) },
	},
	"n8n": {
		ready: "/healthz/readiness",
		setup: func(s *liveService) {
			s.ask("POST", "/rest/owner/setup", map[string]any{"email": someone, "firstName": "Ana", "lastName": "Test", "password": servicePassword})
		},
		login: func(s *liveService) {
			s.ask("POST", "/rest/login", map[string]any{"emailOrLdapLoginId": someone, "password": servicePassword})
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/rest/workflows", map[string]any{"name": value, "nodes": []any{}, "connections": map[string]any{}, "settings": map[string]any{}})
			s.ask("POST", "/rest/credentials", map[string]any{"name": value, "type": "httpBasicAuth", "data": map[string]any{"user": value, "password": value}})
		},
		read: func(s *liveService) map[string]string {
			secrets := ""
			for _, one := range list(s.json("GET", "/rest/credentials", nil), "data") {
				secrets += s.ask("GET", "/rest/credentials/"+text(one, "id")+"?includeData=true", nil)
			}
			return map[string]string{"data": s.ask("GET", "/rest/workflows", nil), "data, its encrypted credentials": secrets}
		},
	},
	"nextcloud": {
		setup: func(s *liveService) {
			page := s.ask("POST", "/index.php", form{"install": "true", "adminlogin": "ana", "adminpass": servicePassword, "dbtype": "pgsql", "dbuser": s.env["POSTGRES_USER"], "dbpass": s.env["POSTGRES_PASSWORD"], "dbname": s.env["POSTGRES_DB"], "dbhost": s.env["POSTGRES_HOST"], "directory": "/var/www/html/data"})
			if status := s.in("su", "-s", "/bin/sh", "www-data", "-c", "php occ status"); !strings.Contains(status, "installed: true") {
				problem, _ := base64.StdEncoding.DecodeString(match(s.T, `initial-state-core-config" value="([^"]+)`, page))
				s.Fatalf("%s: %s", status, problem)
			}
		},
		login: func(s *liveService) {
			// It only answers at the address of its first visit, and here each start has another one.
			s.in("su", "-s", "/bin/sh", "www-data", "-c", "php occ config:system:set trusted_domains 1 --value='*'")
			s.basic("ana", servicePassword)
			s.headers["OCS-APIRequest"] = "true"
		},
		save: func(s *liveService, value string) {
			s.ask("PUT", "/remote.php/dav/files/ana/"+value+".txt", []byte("inside "+value))
		},
		read: func(s *liveService) map[string]string {
			names := s.ask("PROPFIND", "/remote.php/dav/files/ana/", nil)
			files := ""
			for _, value := range []string{"before-the-backup", "after-the-backup", "after-the-restore"} {
				if strings.Contains(names, value) {
					files += s.ask("GET", "/remote.php/dav/files/ana/"+value+".txt", nil)
				}
			}
			return map[string]string{"database": names, "files": files}
		},
	},
	"nocodb": {
		setup: func(s *liveService) {
			s.ask("POST", "/api/v1/auth/user/signup", map[string]any{"email": someone, "password": servicePassword})
		},
		ready: "/api/v1/health",
		login: func(s *liveService) {
			s.headers["Xc-Auth"] = text(s.json("POST", "/api/v1/auth/user/signin", map[string]any{"email": someone, "password": servicePassword}), "token")
		},
		save: func(s *liveService, value string) { s.ask("POST", "/api/v2/meta/bases", object2("title", value)) },
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/v2/meta/bases", nil)) },
	},
	"postgres": {
		save: func(s *liveService, value string) {
			s.in("psql", "-U", "postgres", "app", "-c", "CREATE TABLE IF NOT EXISTS notes (text TEXT)", "-c", "INSERT INTO notes VALUES ('"+value+"')")
		},
		read: func(s *liveService) map[string]string {
			return one("data", s.in("psql", "-U", "postgres", "app", "-Atc", "SELECT text FROM notes"))
		},
	},
	"qdrant": {
		login: func(s *liveService) { s.headers["Api-Key"] = s.env["QDRANT__SERVICE__API_KEY"] },
		save: func(s *liveService, value string) {
			if status, _ := s.answer("GET", "/collections/notes", nil); status == 404 {
				s.ask("PUT", "/collections/notes", map[string]any{"vectors": map[string]any{"size": 2, "distance": "Dot"}})
			}
			s.ask("PUT", "/collections/notes/points?wait=true", map[string]any{"points": []any{map[string]any{"id": time.Now().UnixNano(), "vector": []float64{1, 2}, "payload": object2("text", value)}}})
		},
		read: func(s *liveService) map[string]string {
			return one("data", s.ask("POST", "/collections/notes/points/query", map[string]any{"query": []float64{1, 2}, "with_payload": true}))
		},
	},
	"stirling-pdf": {
		login: func(s *liveService) {
			s.bearer(text(s.json("POST", "/api/v1/auth/login", map[string]any{"username": "admin", "password": servicePassword}), "session", "access_token"))
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/v1/user/admin/saveUser", form{"username": value, "password": servicePassword, "role": "ROLE_USER", "authType": "web", "forceChange": "false"})
			time.Sleep(5 * time.Second) // Its database, H2, writes the file a moment later.
		},
		read: func(s *liveService) map[string]string {
			return one("configs", s.ask("GET", "/api/v1/proprietary/ui-data/admin-settings", nil))
		},
	},
	"umami": {
		login: func(s *liveService) {
			s.bearer(text(s.json("POST", "/api/auth/login", map[string]any{"username": "admin", "password": "umami"}), "token"))
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/websites", map[string]any{"name": value, "domain": "example.com"})
		},
		read: func(s *liveService) map[string]string { return one("database", s.ask("GET", "/api/websites", nil)) },
	},
	"uptime-kuma": {
		setup: func(s *liveService) {
			s.ask("POST", "/setup-database", object2("dbConfig", object2("type", "sqlite")))
			s.until("its database is ready", func() bool {
				out, err := s.send("GET", "/socket.io/?EIO=4&transport=polling", nil)
				return err == nil && strings.Contains(out.body, `"sid"`)
			})
			time.Sleep(10 * time.Second) // It answers before it has all of its tables.
			kuma(s, "", "setup", "ana", servicePassword)
		},
		save: func(s *liveService, value string) {
			kuma(s, "login", "add", map[string]any{"type": "push", "name": value, "interval": 60, "retryInterval": 60, "maxretries": 0, "accepted_statuscodes": []string{"200-299"}, "notificationIDList": map[string]any{}, "conditions": []any{}, "active": false, "pushToken": "abcdefghijklmnopqrstuvwxyz012345"})
		},
		read: func(s *liveService) map[string]string { return one("data", kuma(s, "login", "getMonitorList")) },
	},
	"vaultwarden": {
		setup: func(s *liveService) {
			// The browser makes these from the password. The server only keeps them.
			key := "2.AAAAAAAAAAAAAAAAAAAAAA==|AAAAAAAAAAAAAAAAAAAAAA==|AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			token := strings.Trim(s.ask("POST", "/identity/accounts/register/send-verification-email", map[string]any{"email": someone, "name": "Ana"}), `"`)
			s.ask("POST", "/identity/accounts/register/finish", map[string]any{"email": someone, "emailVerificationToken": token, "masterPasswordHash": servicePassword, "userSymmetricKey": key, "kdf": 0, "kdfIterations": 600000, "userAsymmetricKeys": map[string]any{"publicKey": "AAAA", "encryptedPrivateKey": key}})
		},
		login: func(s *liveService) {
			s.headers["Bitwarden-Client-Version"] = "2026.11.0"
			s.bearer(text(s.json("POST", "/identity/connect/token", form{"grant_type": "password", "username": someone, "password": servicePassword, "scope": "api offline_access", "client_id": "web", "deviceType": "9", "deviceIdentifier": "11111111-1111-4111-8111-111111111111", "deviceName": "test"}), "access_token"))
		},
		save: func(s *liveService, value string) {
			s.ask("POST", "/api/folders", object2("name", "2."+value))
		},
		read: func(s *liveService) map[string]string { return one("data", s.ask("GET", "/api/folders", nil)) },
	},
	"wordpress": {
		setup: func(s *liveService) {
			s.ask("POST", "/wp-admin/install.php?step=2", form{"weblog_title": "Test", "user_name": "ana", "admin_password": servicePassword, "admin_password2": servicePassword, "admin_email": someone, "blog_public": "0", "language": ""})
		},
		save: func(s *liveService, value string) {
			wordpress(s, "wp.newPost", `<struct><member><name>post_title</name><value>`+value+`</value></member><member><name>post_status</name><value>publish</value></member></struct>`)
			wordpress(s, "wp.uploadFile", `<struct><member><name>name</name><value>`+value+`.txt</value></member><member><name>type</name><value>text/plain</value></member><member><name>bits</name><value><base64>`+base64.StdEncoding.EncodeToString([]byte("inside "+value))+`</base64></value></member></struct>`)
		},
		read: func(s *liveService) map[string]string {
			return map[string]string{"database": wordpress(s, "wp.getPosts", "<struct></struct>"), "files": s.in("sh", "-c", "cat $(find /var/www/html/wp-content/uploads -name '*.txt')")}
		},
	},
}

func object2(key string, value any) map[string]any { return map[string]any{key: value} }

func wordpress(s *liveService, method, last string) string {
	s.Helper()
	out := s.ask("POST", "/xmlrpc.php", []byte(`<?xml version="1.0"?><methodCall><methodName>`+method+`</methodName><params><param><value><int>1</int></value></param><param><value>ana</value></param><param><value>`+servicePassword+`</value></param><param><value>`+last+`</value></param></params></methodCall>`))
	if strings.Contains(out, "<fault>") {
		s.Fatalf("%s: %s", method, out)
	}
	return out
}

// kuma talks with Uptime Kuma as its page does: Socket.IO, here by long polling. It returns all that the server says.
func kuma(s *liveService, login, event string, args ...any) string {
	s.Helper()
	path := "/socket.io/?EIO=4&transport=polling"
	s.headers["Content-Type"] = "text/plain;charset=UTF-8"
	path += "&sid=" + match(s.T, `"sid":"([^"]+)"`, s.ask("GET", path, nil))
	s.ask("POST", path, []byte("40"))
	heard := s.ask("GET", path, nil)
	time.Sleep(2 * time.Second) // Before it listens to this connection, what it gets is lost.
	call := func(id, event string, args ...any) {
		message, _ := json.Marshal(append([]any{event}, args...))
		s.ask("POST", path, []byte("42"+id+string(message)))
		for start := time.Now(); !strings.Contains(heard, "43"+id+"["); {
			if time.Since(start) > 30*time.Second {
				s.Fatalf("%s: no answer: %.900s", event, heard)
			}
			part := s.ask("GET", path, nil)
			if heard += part; part == "2" {
				s.ask("POST", path, []byte("3"))
			}
		}
		if answer := heard[strings.Index(heard, "43"+id+"["):]; !strings.Contains(strings.SplitN(answer, "\x1e", 2)[0], `"ok":true`) {
			s.Fatalf("%s: %.500s", event, answer)
		}
	}
	if login != "" {
		call("1", login, map[string]any{"username": "ana", "password": servicePassword, "token": ""})
	}
	call("2", event, args...)
	return heard
}
