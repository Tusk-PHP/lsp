package magento

const (
	// ObjectManager is the interface of Magento's container: its get() gives
	// the shared object of a class, and its create() a new one.
	ObjectManager = `Magento\Framework\ObjectManagerInterface`
	CreateMethod  = "create"
)
