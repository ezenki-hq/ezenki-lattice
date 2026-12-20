package datadashboard

import (
	"context"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

type relationDepartment struct {
	ID     uint   `gorm:"primaryKey"`
	Code   string `gorm:"uniqueIndex"`
	Name   string
	Secret string `admin:"sensitive"`
}
type relationEmployee struct {
	ID             uint `gorm:"primaryKey"`
	Name           string
	ManagerID      *uint
	Manager        *relationEmployee `gorm:"foreignKey:ManagerID;references:ID"`
	DepartmentCode *string
	Department     *relationDepartment `gorm:"foreignKey:DepartmentCode;references:Code"`
	Tasks          []relationTask      `gorm:"foreignKey:EmployeeID;references:ID"`
	Labels         []relationLabel     `gorm:"many2many:relation_employee_labels;"`
	Profile        *relationProfile    `gorm:"foreignKey:EmployeeID;references:ID"`
}
type relationTask struct {
	ID         uint `gorm:"primaryKey"`
	EmployeeID *uint
	Title      string
}
type relationLabel struct {
	ID   uint `gorm:"primaryKey"`
	Name string
}
type relationProfile struct {
	ID         uint `gorm:"primaryKey"`
	EmployeeID *uint
	Bio        string
}

func (relationDepartment) TableName() string { return "relation_departments" }
func (relationEmployee) TableName() string   { return "relation_employees" }
func (relationTask) TableName() string       { return "relation_tasks" }
func (relationLabel) TableName() string      { return "relation_labels" }
func (relationProfile) TableName() string    { return "relation_profiles" }

type relationZone struct {
	Country string `gorm:"primaryKey"`
	Code    string `gorm:"primaryKey"`
	Name    string
}
type relationStore struct {
	ID       uint `gorm:"primaryKey"`
	Country  string
	ZoneCode string
	Zone     *relationZone `gorm:"foreignKey:Country,ZoneCode;references:Country,Code"`
}

func (relationZone) TableName() string  { return "relation_zones" }
func (relationStore) TableName() string { return "relation_stores" }

func relationFixture(t *testing.T) (*gorm.DB, map[string]*modelPolicy) {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/relations.sqlite?_foreign_keys=on"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&relationDepartment{}, &relationEmployee{}, &relationTask{}, &relationLabel{}, &relationProfile{}, &relationStore{}, &relationZone{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"departments": relationDepartment{}, "employees": relationEmployee{}, "tasks": relationTask{}, "labels": relationLabel{}, "profiles": relationProfile{}, "stores": relationStore{}, "zones": relationZone{}}); e != nil {
		t.Fatal(e)
	}
	return db, buildPolicies(store.GetModels(), nil)
}
func TestBelongsToRelationships(t *testing.T) {
	db, policies := relationFixture(t)
	owner := policies["employees"]
	rel := owner.Relationships["Department"]
	if rel == nil || rel.Target == nil || rel.Target.Definition.Key() != "departments" || len(rel.References) != 1 {
		t.Fatalf("belongs-to policy=%+v", rel)
	}
	if rel.References[0].Owner.DBName != "department_code" || rel.References[0].Target.DBName != "code" {
		t.Fatalf("references=%+v", rel.References)
	}
	if self := owner.Relationships["Manager"]; self == nil || self.Target != owner {
		t.Fatalf("self reference was not resolved without recursion: %+v", self)
	}
	department := relationDepartment{Code: "billing", Name: "Billing", Secret: "private"}
	if e := db.Create(&department).Error; e != nil {
		t.Fatal(e)
	}
	moreDepartments := make([]relationDepartment, 9)
	for i := range moreDepartments {
		moreDepartments[i] = relationDepartment{Code: fmt.Sprintf("dept-%02d", i), Name: "Other", Secret: "hidden"}
	}
	if e := db.Create(&moreDepartments).Error; e != nil {
		t.Fatal(e)
	}
	ownerRecord := relationEmployee{Name: "Ada"}
	if e := db.Create(&ownerRecord).Error; e != nil {
		t.Fatal(e)
	}
	member, e := relatedRecords(context.Background(), db, owner, ownerRecord, "Department", querySpec{Page: 1, PerPage: 8})
	if e != nil || member.Total != 0 {
		t.Fatalf("empty membership=%+v err=%v", member, e)
	}
	ownerRecord.DepartmentCode = &department.Code
	keys := []map[string]any{{"ID": department.ID}}
	input := relationInput{State: "set", Keys: keys}
	if e := db.Transaction(func(tx *gorm.DB) error {
		return applyRelationships(context.Background(), tx, owner, ownerRecord, map[string]relationInput{"Department": input})
	}); e != nil {
		t.Fatal(e)
	}
	var reloaded relationEmployee
	if e := db.First(&reloaded, ownerRecord.ID).Error; e != nil {
		t.Fatal(e)
	}
	if reloaded.DepartmentCode == nil || *reloaded.DepartmentCode != "billing" {
		t.Fatalf("belongs-to FK=%v", reloaded.DepartmentCode)
	}
	options, e := relationshipOptions(context.Background(), db, owner, "Department", querySpec{Page: 1, PerPage: 8})
	if e != nil || options.Total != 10 || len(options.Records) != 8 {
		t.Fatalf("options=%+v err=%v", options, e)
	}
	lastPage, e := relationshipOptions(context.Background(), db, owner, "Department", querySpec{Page: 2, PerPage: 8})
	if e != nil || lastPage.Total != 10 || len(lastPage.Records) != 2 {
		t.Fatalf("candidate page=%+v err=%v", lastPage, e)
	}
	if lastPage.Records[0].(*relationDepartment).Secret != "" {
		t.Fatal("sensitive target value crossed relationship query boundary")
	}
	owner.Relationships["Department"].Target.Operations.Read = false
	if _, e := relationshipOptions(context.Background(), db, owner, "Department", querySpec{Page: 1, PerPage: 8}); e == nil {
		t.Fatal("unreadable target exposed options")
	}
	if e := applyRelationships(context.Background(), db, owner, &ownerRecord, map[string]relationInput{"Department": {State: "set", Keys: keys}}); e == nil {
		t.Fatal("forged selection reached unreadable target")
	}
}
func TestCollectionRelationships(t *testing.T) {
	db, policies := relationFixture(t)
	owner := policies["employees"]
	employee := relationEmployee{Name: "Lin"}
	if e := db.Create(&employee).Error; e != nil {
		t.Fatal(e)
	}
	first := relationTask{Title: "one"}
	second := relationTask{Title: "two"}
	if e := db.Create(&[]relationTask{first, second}).Error; e != nil {
		t.Fatal(e)
	}
	rel := owner.Relationships["Tasks"]
	if rel == nil || rel.Target == nil || rel.Kind != "has_many" {
		t.Fatalf("has-many policy=%+v", rel)
	}
	if e := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&relationEmployee{}).Where("id = ?", employee.ID).Update("name", "must roll back").Error; e != nil {
			return e
		}
		return applyRelationships(context.Background(), tx, owner, &employee, map[string]relationInput{"Tasks": {State: "set", Keys: []map[string]any{{"ID": first.ID}}}})
	}); e == nil {
		t.Fatal("target update restriction was bypassed")
	}
	var unchanged relationEmployee
	if e := db.First(&unchanged, employee.ID).Error; e != nil || unchanged.Name != "Lin" {
		t.Fatalf("failed relationship operation did not roll back owner: %+v err=%v", unchanged, e)
	}
	var count int64
	if e := db.Model(&relationTask{}).Where("employee_id = ?", employee.ID).Count(&count).Error; e != nil || count != 0 {
		t.Fatalf("rejected attachment changed targets count=%d err=%v", count, e)
	}
	// Exercise the permitted has-many patch path while preserving members outside
	// the current form page.
	policies["tasks"].Operations.Update = true
	owner.Relationships["Tasks"].Editable = true
	ids := make([]relationTask, 30)
	for i := range ids {
		ids[i] = relationTask{Title: fmt.Sprintf("task-%02d", i+1), EmployeeID: &employee.ID}
	}
	if e := db.Create(&ids).Error; e != nil {
		t.Fatal(e)
	}
	newTask := relationTask{Title: "new"}
	if e := db.Create(&newTask).Error; e != nil {
		t.Fatal(e)
	}
	page, e := relatedRecords(context.Background(), db, owner, &employee, "Tasks", querySpec{Page: 1, PerPage: 8})
	if e != nil || page.Total != 30 || len(page.Records) != 8 {
		t.Fatalf("related page=%+v err=%v", page, e)
	}
	if e := db.Transaction(func(tx *gorm.DB) error {
		return applyRelationships(context.Background(), tx, owner, &employee, map[string]relationInput{"Tasks": {
			State: "patch", AddKeys: []map[string]any{{"ID": newTask.ID}}, RemoveKeys: []map[string]any{{"ID": ids[0].ID}},
		}})
	}); e != nil {
		t.Fatal(e)
	}
	page, e = relatedRecords(context.Background(), db, owner, &employee, "Tasks", querySpec{Page: 1, PerPage: 100})
	if e != nil || page.Total != 30 {
		t.Fatalf("patched membership total=%d err=%v", page.Total, e)
	}
	foundAdded, foundRemoved := false, false
	for _, item := range page.Records {
		task := item.(*relationTask)
		if task.ID == newTask.ID {
			foundAdded = true
		}
		if task.ID == ids[0].ID {
			foundRemoved = true
		}
	}
	if !foundAdded || foundRemoved {
		t.Fatalf("patch did not preserve collection membership: added=%v removed=%v", foundAdded, foundRemoved)
	}
	labels := policies["labels"]
	_ = labels
}
func TestCompositeReferences(t *testing.T) {
	_, policies := relationFixture(t)
	rel := policies["stores"].Relationships["Zone"]
	if rel == nil || rel.Target == nil || len(rel.References) != 2 {
		t.Fatalf("composite references=%+v", rel)
	}
	if rel.References[0].Owner.DBName != "country" || rel.References[1].Owner.DBName != "zone_code" {
		t.Fatalf("composite reference order=%+v", rel.References)
	}
}
func TestRelationshipPolicyRollback(t *testing.T) {
	db, policies := relationFixture(t)
	owner := policies["employees"]
	employee := relationEmployee{Name: "before"}
	if e := db.Create(&employee).Error; e != nil {
		t.Fatal(e)
	}
	label := relationLabel{Name: "safe"}
	if e := db.Create(&label).Error; e != nil {
		t.Fatal(e)
	}
	policies["labels"].Operations.Update = false
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&relationEmployee{}).Where("id = ?", employee.ID).Update("name", "after").Error; e != nil {
			return e
		}
		return applyRelationships(context.Background(), tx, owner, &employee, map[string]relationInput{"Labels": {State: "set", Keys: []map[string]any{{"ID": label.ID}}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	var got relationEmployee
	if e := db.First(&got, employee.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.Name != "after" {
		t.Fatalf("many-to-many target Update=false blocked join-only owner update: %+v", got)
	}
	count := db.Model(&relationEmployee{ID: employee.ID}).Association("Labels").Count()
	if count != 1 {
		t.Fatalf("join association count=%d", count)
	}
}
