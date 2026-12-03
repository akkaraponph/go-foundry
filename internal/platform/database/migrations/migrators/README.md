pressly/goose v3 (ตัวช่วยทำ Version & Rollback) สำหรับ migration แบบ manual

- ลำดับการทำงาน: `migrations.Run` เรียก GORM AutoMigrate (`auto/`) ก่อน แล้วจึงรัน goose
- AutoMigrate สร้างตาราง คอลัมน์ index และ check constraint จาก models ห้ามสร้างตารางของ model ในไฟล์ goose
- ใช้ goose สำหรับสิ่งที่ AutoMigrate ทำไม่ได้: backfill ข้อมูล, rename, drop, เปลี่ยน type, `CREATE INDEX CONCURRENTLY`
- ไฟล์อยู่ใน `sql/` ตั้งชื่อ `NNNNN_description.sql` และมีทั้ง `-- +goose Up` และ `-- +goose Down`
- `00001_baseline.sql` ว่างโดยตั้งใจ เป็นจุดเริ่มประวัติของ goose
- เพิ่มไฟล์ใหม่เท่านั้น ห้ามแก้ไขหรือเปลี่ยนเลขไฟล์ที่ release ไปแล้ว
- `Down` / `DownTo` ย้อนเฉพาะ migration ของ goose และอาจลบข้อมูล ใช้เมื่อได้รับอนุญาตเท่านั้น
