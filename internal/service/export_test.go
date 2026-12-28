package service

// UseConnection is for the tests. Only operations in this package call
// it.
var UseConnection = (*Service).useConnection
