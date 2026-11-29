package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "github.com/duckdb/duckdb-go/v2"
)

// duckdbExtensions is the list of DuckDB extensions required by WeKnora's
// data analysis tool. `spatial` is used for layer metadata (st_read_meta)
// so we can enumerate sheet names from Excel files, while `excel` provides
// the dedicated read_xlsx reader with proper type inference.
var duckdbExtensions = []string{"spatial", "excel"}

// optionalExtensions 报告是否允许扩展下载失败而不中断。
//
// INSTALL 会访问 extensions.duckdb.org，该域名没有国内镜像。国内构建机若
// 无法直连，原本会 panic 导致整个镜像构建失败。设 DUCKDB_EXT_OPTIONAL=true
// 时改为告警继续：代价是数据分析工具的 Excel / 地理图层读取能力不可用，
// 其余功能不受影响。默认仍是严格模式，行为与改动前一致。
func optionalExtensions() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("DUCKDB_EXT_OPTIONAL")))
	return v == "1" || v == "true" || v == "yes"
}

func downloadExtensions() {
	ctx := context.Background()

	sqlDB, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		panic(err)
	}
	defer sqlDB.Close()

	for _, ext := range duckdbExtensions {
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("INSTALL %s;", ext)); err != nil {
			if optionalExtensions() {
				fmt.Fprintf(os.Stderr,
					"[duckdb] WARNING: install %s failed (%v); continuing because DUCKDB_EXT_OPTIONAL is set. "+
						"Excel/geo data-analysis features will be unavailable.\n", ext, err)
				continue
			}
			panic(fmt.Errorf("failed to install %s extension: %w", ext, err))
		}
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("LOAD %s;", ext)); err != nil {
			if optionalExtensions() {
				fmt.Fprintf(os.Stderr, "[duckdb] WARNING: load %s failed (%v); continuing.\n", ext, err)
				continue
			}
			panic(fmt.Errorf("failed to load %s extension: %w", ext, err))
		}
	}
}

func main() {
	downloadExtensions()
}
