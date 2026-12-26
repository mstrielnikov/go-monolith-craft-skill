package nounbounedhttpserver

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func BadServers(r *gin.Engine) {
	_ = http.ListenAndServe(":8080", nil)              // want `do not call http\.ListenAndServe directly`
	_ = http.ListenAndServeTLS(":8443", "a", "b", nil) // want `do not call http\.ListenAndServeTLS directly`
	_ = r.Run(":8080")                                 // want `do not call \(\*gin\.Engine\)\.Run directly`
	_ = r.RunTLS(":8443", "a", "b")                    // want `do not call \(\*gin\.Engine\)\.RunTLS directly`

	_ = &http.Server{ // want `http\.Server literal omits ReadHeaderTimeout`
		Addr: ":8080",
	}
}

func GoodServer(h http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":8080",
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
}
