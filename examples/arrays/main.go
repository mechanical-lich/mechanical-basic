package main

import (
	"github.com/mechanical-lich/mechanical-basic/pkg/basic"
)

func main() {
	mBasic := basic.NewMechanicalBasic()

	code := `
	DIM scores(10)        # 11 slots: indices 0..10

	FOR I = 0 TO 10
		scores[I] = I * I
	NEXT I

	PRINT "scores[0]  = " + scores[0]
	PRINT "scores[5]  = " + scores[5]
	PRINT "scores[10] = " + scores[10]

	scores[5] += 1000
	PRINT "after += : scores[5] = " + scores[5]

	DIM names(2)
	names[0] = "alice"
	names[1] = "bob"
	names[2] = "carol"
	FOR I = 0 TO 2
		PRINT names[I]
	NEXT I
	`

	err := mBasic.Run(code)
	if err != nil {
		panic(err)
	}
}
