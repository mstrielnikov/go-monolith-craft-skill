package noignoredrowserr

type Rows interface {
	Next() bool
	Scan(dest ...*string) error
	Err() error
}

func BadLoop(rows Rows) error {
	for rows.Next() { // want `loop iterates rows\.Next\(\) without checking rows\.Err\(\)`
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
	}
	return nil
}

func GoodLoop(rows Rows) error {
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
	}
	return rows.Err()
}
