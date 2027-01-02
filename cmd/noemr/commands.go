package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/share"
	"github.com/no-emr/platform/pkg/client"
)

// order is the order of noemr help
var order = []string{
	"me", "records", "start", "name",
	"facts", "summary", "documents", "upload", "document", "download", "remove", "review", "tags",
	"grants", "grant", "revoke", "log",
	"inbox", "accept",
	"share", "shares", "unshare", "open",
	"export", "fhir", "import", "delete", "cancel-delete",
}

var commands = map[string]command{
	"me": {"me", "your principal ID (signed in)", func(ctx context.Context, c *cli, args []string) error {
		if _, err := parse(flags(), args, 0); err != nil {
			return err
		}
		id, err := c.api.Me(ctx, c.token)
		if err == nil {
			fmt.Fprintln(c.out, id)
		}
		return err
	}},
	"records": {"records", "the records you can open", func(ctx context.Context, c *cli, args []string) error {
		if _, err := parse(flags(), args, 0); err != nil {
			return err
		}
		list, err := c.api.ListPatients(ctx, c.token, 200, 0)
		if err != nil {
			return err
		}
		if len(list.Records) > 0 {
			t := table(c.out, "RECORD", "ROLE", "SCOPE", "WRITE", "UNTIL")
			for _, r := range list.Records {
				role := r.Role
				if !r.Claimed {
					role += " (not yet claimed)"
				}
				t.row(r.PatientID, role, r.Scope, yesNo(r.CanWrite || r.Role == "owner" || r.Role == "custodian"), when(r.ExpiresAt))
			}
			return t.done(more(list.HasMore, list.TotalCount-len(list.Records)))
		}
		t := table(c.out, "RECORD", "BORN", "SEX", "CREATED")
		for _, p := range list.Patients {
			t.row(p.PatientID, p.DateOfBirth, p.Sex, day(p.CreatedAt))
		}
		return t.done(more(list.HasMore, list.TotalCount-len(list.Patients)))
	}},
	"start": {"start [--custodian --authority TEXT] [--born DATE] [--sex S]", "start a personal record, yours or as custodian", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		custodian := fs.Bool("custodian", false, "")
		authority := fs.String("authority", "", "")
		born := fs.String("born", "", "")
		sex := fs.String("sex", "", "")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		req := client.NewRecord{Role: "owner", DateOfBirth: *born, Sex: *sex, LegalAuthority: *authority}
		if *custodian {
			req.Role = "custodian"
		}
		rec, err := c.api.StartRecord(ctx, c.token, req)
		if err == nil {
			fmt.Fprintf(c.out, "Started record %s as %s.\n", rec.PatientID, rec.Role)
		}
		return err
	}},
	"name": {"name <record> <name>", "the record's name, for the wrong-person check", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, -2)
		if err != nil {
			return err
		}
		if err := c.api.SetName(ctx, c.token, pos[0], strings.Join(pos[1:], " ")); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Name saved.")
		return nil
	}},
	"facts": {"facts [--type FACT_X] [--review] <record>", "current facts, newest first", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		factType := fs.String("type", "", "")
		review := fs.Bool("review", false, "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		q := client.FactQuery{NeedsReviewOnly: *review, Limit: 500}
		if *factType != "" {
			q.FactTypes = []string{*factType}
		}
		page, err := c.api.GetFacts(ctx, c.token, pos[0], q)
		if err != nil {
			return err
		}
		t := table(c.out, "DATE", "TYPE", "WHAT THE SOURCE SAYS", "", "FACT")
		for _, f := range page.Facts {
			t.row(day(f.TS), kind(f.FactType), f.RawName, factNotes(f), f.FactID)
		}
		return t.done(more(page.HasMore, page.TotalCount-len(page.Facts)))
	}},
	"summary": {"summary <record>", "the visit summary, built from current facts", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		s, err := c.api.VisitSummary(ctx, c.token, pos[0])
		if err == nil {
			printSummary(c.out, s)
		}
		return err
	}},
	"documents": {"documents <record>", "documents, newest first", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		list, err := c.api.ListDocuments(ctx, c.token, pos[0], 200, 0)
		if err != nil {
			return err
		}
		t := table(c.out, "RECEIVED", "TYPE", "STATUS", "SIZE", "DOCUMENT")
		for _, d := range list.Documents {
			t.row(day(d.ReceivedAt), d.DocumentType, d.Status, size(d.SizeBytes), d.SourceID)
		}
		return t.done(more(list.HasMore, list.TotalCount-len(list.Documents)))
	}},
	"upload": {"upload [--type T] [--note TEXT] [--key K] <record> <file>", "send a document for extraction", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		docType := fs.String("type", "", "")
		note := fs.String("note", "", "")
		key := fs.String("key", "", "")
		pos, err := parse(fs, args, 2)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(pos[1])
		if err != nil {
			return err
		}
		up, err := c.api.UploadDocument(ctx, c.token, pos[0], client.Upload{Data: data, MimeType: mimeOf(pos[1], data),
			DocumentType: *docType, Note: *note, IdempotencyKey: *key})
		if err != nil {
			return err
		}
		if up.Duplicate {
			fmt.Fprintf(c.out, "Already received as %s (%s).\n", up.SourceID, up.Status)
		} else {
			fmt.Fprintf(c.out, "Received as %s (%s). Check it with: noemr document %s %s\n", up.SourceID, up.Status, pos[0], up.SourceID)
		}
		return nil
	}},
	"document": {"document <record> <document>", "a document's status and what was read from it", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 2)
		if err != nil {
			return err
		}
		d, err := c.api.GetDocument(ctx, c.token, pos[0], pos[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Document %s: %s, %s, %s, received %s\n", d.SourceID, d.DocumentType, d.Status, size(d.SizeBytes), day(d.ReceivedAt))
		var facts []client.Fact
		if len(d.Facts) > 0 && json.Unmarshal(d.Facts, &facts) == nil && len(facts) > 0 {
			t := table(c.out, "TYPE", "WHAT THE SOURCE SAYS", "", "FACT")
			for _, f := range facts {
				t.row(kind(f.FactType), f.RawName, factNotes(f), f.FactID)
			}
			return t.done("")
		}
		return nil
	}},
	"download": {"download <record> <document> <file>", "save the original document", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 3)
		if err != nil {
			return err
		}
		data, err := c.api.DownloadDocument(ctx, c.token, pos[0], pos[1])
		if err != nil {
			return err
		}
		return save(c.out, pos[2], data)
	}},
	"remove": {"remove --yes <record> <document>", "erase one document and the facts from it", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		yes := fs.Bool("yes", false, "")
		pos, err := parse(fs, args, 2)
		if err != nil {
			return err
		}
		if !*yes {
			return fmt.Errorf("removing a document cannot be undone; add --yes to confirm")
		}
		r, err := c.api.RemoveDocument(ctx, c.token, pos[0], pos[1])
		if err == nil {
			fmt.Fprintf(c.out, "Removed %s and %d facts from it.\n", r.SourceID, r.FactsRemoved)
		}
		return err
	}},
	"review": {"review <record> <fact> confirmed|rejected", "record your review of a fact (signed in)", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 3)
		if err != nil {
			return err
		}
		r, err := c.api.ReviewFact(ctx, c.token, pos[0], pos[1], pos[2])
		if err == nil {
			fmt.Fprintf(c.out, "Fact %s %s.\n", r.FactID, r.Decision)
		}
		return err
	}},
	"tags": {"tags [--axis A] <search>", "search the tag ontology", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		axis := fs.String("axis", "", "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		page, err := c.api.ListTags(ctx, c.token, client.TagQuery{Axis: *axis, Search: pos[0], Limit: 200})
		if err != nil {
			return err
		}
		t := table(c.out, "TAG", "AXIS", "NAME")
		for _, tag := range page.Tags {
			t.row(tag.TagID, tag.Axis, tag.DisplayName)
		}
		return t.done(more(page.HasMore, page.TotalCount-len(page.Tags)))
	}},

	"grants": {"grants <record>", "who has access, revoked grants included", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		grants, err := c.api.ListGrants(ctx, c.token, pos[0])
		if err != nil {
			return err
		}
		t := table(c.out, "GRANT", "PRINCIPAL", "ROLE", "SCOPE", "WRITE", "UNTIL", "ENDED")
		for _, g := range grants {
			t.row(g.GrantID, g.PrincipalID, g.Role, g.Scope, yesNo(g.CanWrite), when(g.ExpiresAt), when(g.RevokedAt))
		}
		return t.done("")
	}},
	"grant": {"grant [--write] [--summary] [--days N] <record> <principal> caregiver|viewer|app", "give someone access (owner or custodian)", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		write := fs.Bool("write", false, "")
		summary := fs.Bool("summary", false, "")
		days := fs.Int("days", 0, "")
		pos, err := parse(fs, args, 3)
		if err != nil {
			return err
		}
		req := client.NewGrant{PrincipalID: pos[1], Role: pos[2], CanWrite: *write}
		if *summary {
			req.Scope = "summary"
		}
		if *days > 0 {
			until := time.Now().Add(time.Duration(*days) * 24 * time.Hour)
			req.ExpiresAt = &until
		}
		g, err := c.api.CreateGrant(ctx, c.token, pos[0], req)
		if err == nil {
			fmt.Fprintf(c.out, "Granted %s to %s as %s (grant %s%s).\n", pos[0], g.PrincipalID, g.Role, g.GrantID, untilText(g.ExpiresAt))
		}
		return err
	}},
	"revoke": {"revoke <record> <grant>", "end a grant now", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 2)
		if err != nil {
			return err
		}
		g, err := c.api.RevokeGrant(ctx, c.token, pos[0], pos[1])
		if err == nil {
			fmt.Fprintf(c.out, "Grant %s ended.\n", g.GrantID)
		}
		return err
	}},
	"log": {"log [--limit N] <record>", "who read or changed the record, newest first", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		limit := fs.Int("limit", 50, "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		page, err := c.api.AccessLog(ctx, c.token, pos[0], *limit, 0)
		if err != nil {
			return err
		}
		t := table(c.out, "WHEN", "WHO", "ACTION", "WHAT", "VIEWER")
		for _, e := range page.Entries {
			t.row(e.At.Local().Format("2006-01-02 15:04"), e.Actor, e.Action, e.Resource, e.ViewerName)
		}
		return t.done(more(page.HasMore, page.TotalCount-len(page.Entries)))
	}},

	"inbox": {"inbox <record>", "documents held until you accept them", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		held, err := c.api.Inbox(ctx, c.token, pos[0])
		if err != nil {
			return err
		}
		t := table(c.out, "HELD", "WHY", "SENDER", "SIZE", "DOCUMENT")
		for _, h := range held {
			t.row(day(h.HeldAt), strings.ReplaceAll(h.Reason, "_", " "), h.Sender, size(h.SizeBytes), h.SourceID)
		}
		return t.done("")
	}},
	"accept": {"accept <record> <document>", "accept a held document; it is then read", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 2)
		if err != nil {
			return err
		}
		if err := c.api.AcceptHeld(ctx, c.token, pos[0], pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Accepted %s.\n", pos[1])
		return nil
	}},

	"share": {"share [--days N] [--passcode-file F] [--leave-out FACT,...] <record>", "freeze the visit summary into a share link", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		days := fs.Int("days", 7, "")
		passcodeFile := fs.String("passcode-file", "", "")
		leaveOut := fs.String("leave-out", "", "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		req := client.NewShare{ExpiresAt: time.Now().Add(time.Duration(*days) * 24 * time.Hour)}
		if req.Passcode, err = secret(*passcodeFile); err != nil {
			return err
		}
		if *leaveOut != "" {
			req.LeaveOut = strings.Split(*leaveOut, ",")
		}
		s, err := c.api.CreateShare(ctx, c.token, pos[0], req)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Share %s, until %s, %d documents attached.\n", s.ShareID, day(s.ExpiresAt), s.Documents)
		fmt.Fprintf(c.out, "Link (shown once; the key after # is not stored): %s\n", s.Link(c.api.BaseURL()))
		fmt.Fprintf(c.out, "Or from a terminal: noemr open %s %s\n", s.ShareID, s.Key)
		return nil
	}},
	"shares": {"shares <record>", "share links and their state", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		shares, err := c.api.ListShares(ctx, c.token, pos[0])
		if err != nil {
			return err
		}
		t := table(c.out, "SHARE", "STATE", "CREATED", "UNTIL", "PASSCODE", "DOCUMENTS")
		for _, s := range shares {
			t.row(s.ShareID, s.State, day(s.CreatedAt), day(s.ExpiresAt), yesNo(s.Passcode), fmt.Sprint(s.Documents))
		}
		return t.done("")
	}},
	"unshare": {"unshare <record> <share>", "end a share link now", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 2)
		if err != nil {
			return err
		}
		s, err := c.api.EndShare(ctx, c.token, pos[0], pos[1])
		if err == nil {
			fmt.Fprintf(c.out, "Share %s ended.\n", s.ShareID)
		}
		return err
	}},
	"open": {"open [--passcode-file F] [--viewer NAME] [--save DIR] <share> <key>", "open a share link (no sign-in)", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		passcodeFile := fs.String("passcode-file", "", "")
		viewer := fs.String("viewer", "", "")
		dir := fs.String("save", "", "")
		pos, err := parse(fs, args, 2)
		if err != nil {
			return err
		}
		passcode, err := secret(*passcodeFile)
		if err != nil {
			return err
		}
		sealed, err := c.api.OpenShare(ctx, pos[0], passcode, *viewer)
		if err != nil {
			return err
		}
		// The key never reaches the server: the copy is opened here
		cp, err := share.OpenCopy(pos[1], pos[0], sealed)
		if err != nil {
			return fmt.Errorf("the key does not open this share")
		}
		var s client.VisitSummary
		if err := convert(cp.Summary, &s); err != nil {
			return err
		}
		printSummary(c.out, &s)
		if len(cp.Documents) > 0 && *dir == "" {
			fmt.Fprintf(c.out, "\n%d documents attached; add --save DIR to keep them.\n", len(cp.Documents))
		}
		for _, d := range cp.Documents {
			if *dir == "" {
				break
			}
			if err := save(c.out, filepath.Join(*dir, d.SourceID+extension(d.MimeType)), d.Content); err != nil {
				return err
			}
		}
		return nil
	}},

	"export": {"export [--passphrase-file F] <record> <archive.zip>", "write the whole record to one archive", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		passFile := fs.String("passphrase-file", "", "")
		pos, err := parse(fs, args, 2)
		if err != nil {
			return err
		}
		pass, err := secret(*passFile)
		if err != nil {
			return err
		}
		ex, err := c.api.CreateExport(ctx, c.token, pos[0], pass)
		if err != nil {
			return err
		}
		data, err := c.api.DownloadExport(ctx, c.token, pos[0], ex.ExportID)
		if err != nil {
			return err
		}
		return save(c.out, pos[1], data)
	}},
	"fhir": {"fhir <record> <bundle.json>", "current facts as a FHIR R4 bundle, for other systems", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 2)
		if err != nil {
			return err
		}
		data, err := c.api.FHIR(ctx, c.token, pos[0])
		if err != nil {
			return err
		}
		return save(c.out, pos[1], data)
	}},
	"import": {"import [--passphrase-file F] <archive.zip>", "restore an export as a record you own", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		passFile := fs.String("passphrase-file", "", "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		pass, err := secret(*passFile)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(pos[0])
		if err != nil {
			return err
		}
		im, err := c.api.ImportRecord(ctx, c.token, data, pass)
		if err == nil {
			fmt.Fprintf(c.out, "Imported record %s: %d facts, %d documents. Old grants are history; grant access again here.\n", im.PatientID, im.Facts, im.Documents)
		}
		return err
	}},
	"delete": {"delete --yes <record>", "lock the record now and erase it after the window", func(ctx context.Context, c *cli, args []string) error {
		fs := flags()
		yes := fs.Bool("yes", false, "")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if !*yes {
			return fmt.Errorf("deleting the record erases everything in it after the window; export first, then add --yes to confirm")
		}
		d, err := c.api.RequestDeletion(ctx, c.token, pos[0])
		if err == nil {
			fmt.Fprintf(c.out, "Record %s is locked and will be erased after %s. Cancel with: noemr cancel-delete %s\n",
				d.PatientID, d.EraseAfter.Local().Format("2006-01-02 15:04"), d.PatientID)
		}
		return err
	}},
	"cancel-delete": {"cancel-delete <record>", "cancel a deletion inside the window", func(ctx context.Context, c *cli, args []string) error {
		pos, err := parse(flags(), args, 1)
		if err != nil {
			return err
		}
		if err := c.api.CancelDeletion(ctx, c.token, pos[0]); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Deletion cancelled; the record, its grants and its shares are open again.")
		return nil
	}},
}

func flags() *flag.FlagSet {
	fs := flag.NewFlagSet("noemr", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse reads flags anywhere among the arguments. want is the exact number
// of positional arguments, or -n for at least n.
func parse(fs *flag.FlagSet, args []string, want int) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, errUsage
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if (want >= 0 && len(pos) != want) || (want < 0 && len(pos) < -want) {
		return nil, errUsage
	}
	return pos, nil
}

// secret reads a passphrase or passcode from a file, so it stays out of
// shell history; "" means none
func secret(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

// save writes a new file readable by its owner only, never over an existing one
func save(out io.Writer, path string, data []byte) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved %s (%s).\n", path, size(int64(len(data))))
	return nil
}

func mimeOf(path string, data []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); t != "" {
		return strings.TrimSpace(strings.Split(t, ";")[0])
	}
	return strings.Split(http.DetectContentType(data), ";")[0]
}

func extension(mimeType string) string {
	switch mimeType {
	case "application/pdf":
		return ".pdf"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	}
	if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
		return exts[0]
	}
	return ""
}

func convert(from, to interface{}) error {
	b, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, to)
}
